package reminders

import (
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

// What an earlier version accepted and the database cannot read (or, for the last, should never have been allowed).
var unreadableTimes = []string{"0000-01-01T00:00:00Z", "2026-01-01T00:00:00+23:59", "9999-12-31T23:59:59-23:00", "2026-01-01T00:00:00+99:00", "not a time"}

// store sets a reminder's time directly, as a row written before the validators were tightened.
func (w *world) corrupt(rem, value string) {
	w.t.Helper()
	res, err := rawDB.Exec(`UPDATE entities SET fields = jsonb_set(fields, '{remind_at,value}', to_jsonb($2::text)) WHERE id=$1`, rem, value)
	if err != nil {
		w.t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		w.t.Fatalf("corrupted %d rows", n)
	}
}

func TestAnUnreadableStoredTimeDoesNotStopOtherPeoplesReminders(t *testing.T) {
	for _, bad := range unreadableTimes {
		w := newWorld(t)
		kim := w.user("kim")
		w.subscribe(w.sam, "https://push.example/sam")
		w.subscribe(kim, "https://push.example/kim")
		broken := w.listWithTask(kim, "broken", w.now.Add(-time.Minute))
		w.corrupt(broken.rem, bad)
		w.listWithTask(w.sam, "Take medicine", w.now.Add(-time.Minute))
		if n := w.pass(); n != 1 || w.snd.calls[0].payload.Title != "Take medicine" {
			t.Fatalf("%q: sent %d, calls %+v", bad, n, w.snd.calls)
		}
	}
}

func TestTheServerRefusesTimesTheDatabaseCannotRead(t *testing.T) {
	w := newWorld(t)
	sc := w.listWithTask(w.sam, "x", w.now.Add(time.Hour))
	for _, bad := range unreadableTimes {
		res, err := st.Push(ctx, w.sam.ID, []merge.Change{w.change(merge.TypeReminder, sc.rem, "remind_at", bad)})
		if err != nil || res[0].OK {
			t.Errorf("%q was accepted (err %v)", bad, err)
		}
	}
}

// The edges that are allowed must really be readable by the database, so the pattern and PostgreSQL agree.
func TestEveryAllowedTimeCanBeReadByTheDatabase(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "x", w.now.Add(time.Hour))
	for _, ok := range []string{"1900-01-01T00:00:00+14:00", "9999-12-31T23:59:59-14:00", "2026-01-01T00:00:00.123456789-13:59"} {
		w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "remind_at", ok))
		if _, err := st.DueReminders(ctx, w.now); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func TestTheDailySummaryStillGoesOutWhenTheReminderPassFails(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, nil)
	w.dueTask(w.sam, "", "Pay rent", "2026-11-18")
	w.now = nyAt(7, 0)
	if _, err := rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN retry_at TO retry_at_gone`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = rawDB.Exec(`ALTER TABLE reminder_state RENAME COLUMN retry_at_gone TO retry_at`) })
	if _, err := w.sched.RunOnce(ctx); err == nil {
		t.Fatal("the broken reminder pass was not reported")
	}
	if len(digests(w)) != 1 {
		t.Fatalf("summaries sent: %d, want 1", len(digests(w)))
	}
}
