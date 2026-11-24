package store

import (
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/when"
)

func TestOpenRefusesAnUnreachableDatabase(t *testing.T) {
	if _, err := Open("host=127.0.0.1 port=1 user=x dbname=x sslmode=disable connect_timeout=1"); err == nil {
		t.Fatal("Open reported success for a database that is not there")
	}
	if _, err := Open("this is not a connection string"); err == nil {
		t.Fatal("Open accepted a malformed connection string")
	}
}

func TestCaptureValidation(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "cora")
	long := strings.Repeat("x", 201)
	for _, c := range []struct {
		name string
		req  CaptureReq
		want string
	}{
		{"NUL in the title", CaptureReq{URL: "https://example.com/a", Title: "a\x00b", NewList: "L"}, "NUL"},
		{"a list name over 200 characters", CaptureReq{URL: "https://example.com/a", Title: "A", NewList: long}, "200 characters"},
		{"neither a valid list id nor a new list", CaptureReq{URL: "https://example.com/a", Title: "A", ListID: "nope"}, "bad list id"},
		{"an id that is not a uuid", CaptureReq{URL: "https://example.com/a", Title: "A", NewList: "L", ID: "nope"}, "lower-case UUID"},
	} {
		if _, err := s.Capture(ctx, u.ID, c.req); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error containing %q", c.name, err, c.want)
		}
	}
	// The same checks guard the spoken route.
	if _, err := s.CaptureSay(ctx, u.ID, SayReq{Text: "add milk", ID: newID(), DefaultList: long}); err == nil || !strings.Contains(err.Error(), "200 characters") {
		t.Errorf("a default list name over 200 characters: %v", err)
	}
}

func TestSubscriptionLabelsAreClippedAndMovedBetweenPeople(t *testing.T) {
	s := requireDB(t)
	a, b := mkUser(t, s, "amy"), mkUser(t, s, "ben")
	if err := s.SaveSubscription(ctx, a.ID, "https://push.example/1", "p", "a", strings.Repeat("L", 500), strings.Repeat("U", 500)); err != nil {
		t.Fatal(err)
	}
	subs, err := s.Subscriptions(ctx, a.ID)
	if err != nil || len(subs) != 1 {
		t.Fatalf("%v %v", subs, err)
	}
	if n := len([]rune(subs[0].Label)); n > 80 {
		t.Errorf("label kept %d characters, want at most 80", n)
	}
	// Whoever signs in on a shared device owns its notifications from then on.
	if err := s.SaveSubscription(ctx, b.ID, "https://push.example/1", "p", "a", "tablet", "ua"); err != nil {
		t.Fatal(err)
	}
	if subs, _ := s.Subscriptions(ctx, a.ID); len(subs) != 0 {
		t.Error("the first person still receives notifications on a device someone else signed in on")
	}
	if subs, _ := s.Subscriptions(ctx, b.ID); len(subs) != 1 {
		t.Error("the second person does not own the device")
	}
}

func TestReminderActionsOnThingsThatAreNotThere(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "rita")
	d := newDev(t, "d1")
	missing := newID()
	if err := s.SnoozeReminder(ctx, u.ID, missing, time.Now().Add(time.Hour)); err != ErrNotFound {
		t.Errorf("snooze of a missing reminder: %v", err)
	}
	if err := s.CompleteReminderTask(ctx, u.ID, missing); err != ErrNotFound {
		t.Errorf("complete via a missing reminder: %v", err)
	}
	if err := s.serverEdit(ctx, u.ID, merge.TypeTask, missing, nil); err != ErrNotFound {
		t.Errorf("server edit of a missing entity: %v", err)
	}

	// A reminder whose task has since been removed from the database altogether.
	lid, tid := newID(), newID()
	mustOK(t, push(t, s, u, d.list(lid, "L"), d.task(tid, lid, "T", "V", nil)))
	rid := merge.ReminderID(u.ID, tid)
	mustOK(t, push(t, s, u, d.change(merge.TypeReminder, rid, "task_id", tid, "remind_at", "2030-01-01T00:00:00Z")))
	if _, err := s.db.Exec(`DELETE FROM entities WHERE type='task' AND id=$1`, tid); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteReminderTask(ctx, u.ID, rid); err != ErrNotFound {
		t.Errorf("complete when the task is gone: %v", err)
	}
}

func TestAdvanceReminderQuietlyIgnoresWhatItCannotRead(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "ivan")
	now := time.Now()
	// A stored time that is not a time, and a repeat rule nobody defined, are left alone (nothing is
	// rewritten, nothing errors): the reminder simply stops repeating.
	for _, d := range []DueReminder{
		{ID: newID(), OwnerID: u.ID, At: "not a time", Repeat: "daily"},
		{ID: newID(), OwnerID: u.ID, At: now.UTC().Format(time.RFC3339), Repeat: "never-heard-of-it", TZ: "UTC"},
		{ID: newID(), OwnerID: u.ID, At: now.UTC().Format(time.RFC3339), Repeat: "never-heard-of-it", Mode: "follow", TZ: "UTC", Wall: "09:00"},
	} {
		if err := s.AdvanceReminder(ctx, d, now); err != nil {
			t.Errorf("%+v: %v", d, err)
		}
	}
}

func TestAFollowingReminderAdvancesToTomorrowInTheOwnersZone(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "iris")
	d := newDev(t, "d1")
	lid, tid, rid := newID(), newID(), newID()
	due := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	mustOK(t, push(t, s, u, d.list(lid, "L"), d.task(tid, lid, "T", "V", nil)))
	mustOK(t, push(t, s, u, d.change(merge.TypeReminder, rid, "task_id", tid, "remind_at", due.Format(time.RFC3339), "repeat", "daily", "tz", "UTC", "tz_mode", "follow", "wall", "09:00")))

	dr := DueReminder{ID: rid, OwnerID: u.ID, TaskID: tid, ListID: lid, At: due.Format(time.RFC3339), Repeat: "daily", Mode: "follow", Wall: "09:00", TZ: "UTC"}
	dr.Prefs.TZ = "Asia/Tokyo" // the owner is somewhere else now: that zone decides what 09:00 means
	if err := s.AdvanceReminder(ctx, dr, time.Now()); err != nil {
		t.Fatal(err)
	}
	var at, last string
	if err := s.db.QueryRow(`SELECT fields->'remind_at'->>'value', fields->'last_due'->>'value' FROM entities WHERE type='reminder' AND id=$1`, rid).Scan(&at, &last); err != nil {
		t.Fatal(err)
	}
	next, err := time.Parse(time.RFC3339, at)
	if err != nil || !next.After(time.Now()) {
		t.Fatalf("remind_at = %q (%v), want a time in the future", at, err)
	}
	if tokyo, _ := time.LoadLocation("Asia/Tokyo"); next.In(tokyo).Format("15:04") != "09:00" {
		t.Errorf("next reminder %s is not 09:00 in the owner's zone", next.In(time.UTC))
	}
	if last != due.Format(time.RFC3339) {
		t.Errorf("last_due = %q, want the occurrence that just fired (%s)", last, due.Format(time.RFC3339))
	}
}

func TestExportOmitsDeletedListsAndTasks(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "nell")
	d := newDev(t, "d1")
	keep, gone, t1, t2 := newID(), newID(), newID(), newID()
	mustOK(t, push(t, s, u, d.list(keep, "Keep"), d.task(t1, keep, "Stays", "V", nil), d.task(t2, keep, "Removed", "W", nil), d.list(gone, "Gone")))
	mustOK(t, push(t, s, u, d.change(merge.TypeTask, t2, "deleted", true), d.change(merge.TypeList, gone, "deleted", true)))
	out, err := s.ExportAll(ctx, u.ID, "9.9.9")
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Lists) != 1 || out.Lists[0].ID != keep {
		t.Fatalf("lists = %+v, want only the live one", out.Lists)
	}
	if got := out.Lists[0].Tasks; len(got) != 1 || got[0]["title"] != "Stays" {
		t.Fatalf("tasks = %+v, want only the live one", got)
	}
}

func TestWhenSummaryAndTheZoneAReadingUses(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	sameDay := time.Date(2030, 1, 2, 14, 0, 0, 0, loc)
	nextDay := time.Date(2030, 1, 1, 9, 0, 0, 0, loc)
	if got := whenSummary(when.Result{}, loc); got != "" {
		t.Errorf("no date: %q", got)
	}
	if got := whenSummary(when.Result{Due: "2030-01-02"}, loc); got != " Due Wed Jan 2." {
		t.Errorf("due only: %q", got)
	}
	if got := whenSummary(when.Result{Due: "2030-01-02", Remind: &sameDay}, loc); got != " Due Wed Jan 2, reminder at 2:00 PM." {
		t.Errorf("reminder the same day: %q", got)
	}
	if got := whenSummary(when.Result{Due: "2030-01-02", Remind: &nextDay}, loc); got != " Due Wed Jan 2, reminder Tue Jan 1 at 9:00 AM." {
		t.Errorf("reminder the day before: %q", got)
	}

	s := requireDB(t)
	u := mkUser(t, s, "zed")
	if l := s.zoneFor(ctx, u.ID, "Europe/Paris"); l.String() != "Europe/Paris" {
		t.Errorf("a requested zone is used: %v", l)
	}
	if l := s.zoneFor(ctx, u.ID, "Not/AZone"); l != time.Local {
		t.Errorf("an unknown zone and no saved one falls back to the server's: %v", l)
	}
	if err := s.SaveSettings(ctx, u.ID, Settings{PushEnabled: true, SnoozeMinutes: 10, TZ: "Asia/Tokyo"}); err != nil {
		t.Fatal(err)
	}
	if l := s.zoneFor(ctx, u.ID, strings.Repeat("Z", 100)); l.String() != "Asia/Tokyo" {
		t.Errorf("an over-long request falls back to the saved zone: %v", l)
	}
}

// A reminder set for "the due day" is an ordinary reminder to the server: it fires at remind_at, and while its task has
// no due date the app leaves remind_at null, so nothing fires.
func TestADueDayReminderFiresOnlyWhileItHasADate(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "dora")
	d := newDev(t, "d1")
	lid, tid, rid := newID(), newID(), newID()
	past := time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Format(time.RFC3339)
	mustOK(t, push(t, s, u, d.list(lid, "L"), d.task(tid, lid, "T", "V", nil)))
	mustOK(t, push(t, s, u, d.change(merge.TypeReminder, rid, "task_id", tid, "remind_at", past, "on_due", "07:00", "tz", "UTC")))
	has := func() bool {
		due, err := s.DueReminders(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range due {
			if r.ID == rid {
				return true
			}
		}
		return false
	}
	if !has() {
		t.Fatal("a due-day reminder whose time has come was not offered")
	}
	// The task lost its date: the app nulls remind_at, and the server must not fire anything.
	mustOK(t, push(t, s, u, d.change(merge.TypeReminder, rid, "remind_at", nil)))
	if has() {
		t.Error("a reminder waiting for a due date was offered")
	}
	// The date came back, in the future: still quiet. Then it passes: it fires, once.
	later := time.Now().UTC().Add(time.Hour).Truncate(time.Second).Format(time.RFC3339)
	mustOK(t, push(t, s, u, d.change(merge.TypeReminder, rid, "remind_at", later)))
	if has() {
		t.Error("a reminder for a later day was offered early")
	}
	due, err := s.DueReminders(ctx, time.Now().Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range due {
		found = found || r.ID == rid
	}
	if !found {
		t.Error("the reminder was not offered once its day came")
	}
}
