package reminders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

const testSchema = "t_reminders"

var (
	st    *store.Store
	rawDB *sql.DB
	ctx   = context.Background()
)

func TestMain(m *testing.M) {
	host, user, pw, name := os.Getenv("PGHOST"), os.Getenv("PGUSER"), os.Getenv("PGPASSWORD"), os.Getenv("PGDATABASE")
	if host != "" && user != "" && strings.Contains(strings.ToLower(name), "test") {
		port, ssl := os.Getenv("PGPORT"), os.Getenv("PGSSLMODE")
		if port == "" {
			port = "5432"
		}
		if ssl == "" {
			ssl = "disable"
		}
		dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s", host, port, user, pw, name, ssl)
		admin, err := sql.Open("postgres", dsn)
		if err == nil {
			_, err = admin.Exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE; CREATE SCHEMA ` + testSchema)
			admin.Close()
		}
		if err == nil {
			if s, e := store.Open(dsn + " search_path=" + testSchema); e == nil {
				if db, e2 := sql.Open("postgres", dsn+" search_path="+testSchema); e2 == nil {
					st, rawDB = s, db
				}
			}
		}
	}
	if st == nil {
		fmt.Println("NOTE: reminder tests skipped - set PGHOST/PGUSER/PGPASSWORD/PGDATABASE (PGDATABASE must contain \"test\")")
	}
	code := m.Run()
	if st != nil {
		st.Close()
		rawDB.Close()
	}
	os.Exit(code)
}

// ---- fakes and helpers ----

type call struct {
	sub     store.Subscription
	payload Payload
}

type fakeSender struct {
	mu     sync.Mutex
	calls  []call
	status map[string]int // endpoint -> status (default 201)
	errFor map[string]error
}

func (f *fakeSender) Send(_ context.Context, sub store.Subscription, payload []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var p Payload
	_ = json.Unmarshal(payload, &p)
	f.calls = append(f.calls, call{sub, p})
	if e := f.errFor[sub.Endpoint]; e != nil {
		return 0, e
	}
	if s, ok := f.status[sub.Endpoint]; ok {
		return s, nil
	}
	return 201, nil
}

func (f *fakeSender) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

type world struct {
	t     *testing.T
	sam   store.User
	clk   *hlc.Clock
	snd   *fakeSender
	sched *Scheduler
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	if st == nil {
		t.Skip("no test database configured")
	}
	if _, err := rawDB.Exec(`TRUNCATE reminder_state, push_subscriptions, conflicts, entities, list_members, lists, sessions, users CASCADE`); err != nil {
		t.Fatal(err)
	}
	clk, _ := hlc.New("samphone")
	w := &world{t: t, clk: clk, snd: &fakeSender{status: map[string]int{}, errFor: map[string]error{}}, now: time.Now().UTC().Truncate(time.Second)}
	w.sam = w.user("sam")
	w.sched = &Scheduler{Store: st, Sender: w.snd, Now: func() time.Time { return w.now }, SnoozeMinutes: 10}
	return w
}

func (w *world) user(name string) store.User {
	u, err := st.UpsertUser(ctx, "sub-"+name, name, strings.ToUpper(name[:1])+name[1:])
	if err != nil {
		w.t.Fatal(err)
	}
	return u
}

func jv(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (w *world) change(typ, id string, kv ...any) merge.Change {
	c := merge.Change{Type: typ, ID: id, Fields: map[string]merge.FieldState{}}
	for i := 0; i < len(kv); i += 2 {
		c.Fields[kv[i].(string)] = merge.FieldState{Value: jv(kv[i+1]), Stamp: w.clk.Now()}
	}
	return c
}

func (w *world) push(u store.User, cs ...merge.Change) {
	w.t.Helper()
	res, err := st.Push(ctx, u.ID, cs)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, r := range res {
		if !r.OK {
			w.t.Fatalf("rejected: %s", r.Error)
		}
	}
}

type scene struct{ list, task, rem string }

// listWithTask makes a list, a task in it, and (for the owner) a reminder at `at`.
func (w *world) listWithTask(owner store.User, title string, at time.Time) scene {
	s := scene{list: uuid.NewString(), task: uuid.NewString(), rem: uuid.NewString()}
	w.push(owner,
		w.change(merge.TypeList, s.list, "name", "Groceries"),
		w.change(merge.TypeTask, s.task, "list_id", s.list, "parent_id", nil, "title", title, "position", "V"),
		w.change(merge.TypeReminder, s.rem, "task_id", s.task, "remind_at", at.UTC().Format(time.RFC3339)),
	)
	return s
}

func (w *world) subscribe(u store.User, endpoint string) {
	if err := st.SaveSubscription(ctx, u.ID, endpoint, "p256dh-key-aaaa", "auth-key-aaaa", "phone", "test"); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) pass() int {
	w.t.Helper()
	n, err := w.sched.RunOnce(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

// ---- tests ----

func TestDueReminderIsSentOnceToEveryDevice(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.subscribe(w.sam, "https://push.example/laptop")
	sc := w.listWithTask(w.sam, "Buy milk", w.now.Add(-time.Minute))

	if n := w.pass(); n != 2 {
		t.Fatalf("sent %d, want 2 (one per device)", n)
	}
	c := w.snd.calls[0].payload
	if c.Title != "Buy milk" || c.ID != sc.rem || c.URL != "/#/l/"+sc.list || c.SnoozeLabel != "Snooze 10m" || !strings.Contains(c.Body, "Groceries") {
		t.Fatalf("payload = %+v", c)
	}
	if n := w.pass(); n != 0 || w.snd.n() != 2 {
		t.Fatalf("a second pass re-sent the reminder (sent %d, total %d)", n, w.snd.n())
	}
}

func TestFutureReminderWaitsThenFires(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "Later", w.now.Add(2*time.Hour))
	if w.pass() != 0 {
		t.Fatal("fired early")
	}
	w.now = w.now.Add(3 * time.Hour)
	if w.pass() != 1 {
		t.Fatal("did not fire once due")
	}
}

func TestReminderSetOfflineAndSyncedLateFiresImmediately(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	// The time was 40 minutes ago, but the reminder only reaches the server now.
	w.listWithTask(w.sam, "Set while offline", w.now.Add(-40*time.Minute))
	if w.pass() != 1 {
		t.Fatal("a late-arriving reminder was not announced at once")
	}
}

func TestClosedWorkIsNotAnnounced(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	past := w.now.Add(-time.Minute)
	done, deletedTask, deletedRem, deletedList := w.listWithTask(w.sam, "done", past), w.listWithTask(w.sam, "deleted task", past), w.listWithTask(w.sam, "deleted reminder", past), w.listWithTask(w.sam, "deleted list", past)
	w.push(w.sam, w.change(merge.TypeTask, done.task, "completed", true))
	w.push(w.sam, w.change(merge.TypeTask, deletedTask.task, "deleted", true))
	w.push(w.sam, w.change(merge.TypeReminder, deletedRem.rem, "deleted", true))
	w.push(w.sam, w.change(merge.TypeList, deletedList.list, "deleted", true))
	if n := w.pass(); n != 0 {
		t.Fatalf("announced %d reminders for closed work: %+v", n, w.snd.calls)
	}
}

func TestSomeoneRemovedFromAListIsNotNotifiedAboutIt(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	sc := w.listWithTask(w.sam, "Shared", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	kimRem := uuid.NewString()
	kc, _ := hlc.New("kimphone")
	res, _ := st.Push(ctx, kim.ID, []merge.Change{{Type: merge.TypeReminder, ID: kimRem, Fields: map[string]merge.FieldState{
		"task_id":   {Value: jv(sc.task), Stamp: kc.Now()},
		"remind_at": {Value: jv(w.now.Add(time.Hour).UTC().Format(time.RFC3339)), Stamp: kc.Now()},
	}}})
	if !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if err := st.RemoveMember(ctx, w.sam.ID, sc.list, kim.ID); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(2 * time.Hour)
	w.pass()
	for _, c := range w.snd.calls {
		if c.sub.UserID == kim.ID {
			t.Fatal("Kim was notified about a list she was removed from")
		}
	}
}

func TestOnlyTheOwnersDevicesAreNotified(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	w.subscribe(w.sam, "https://push.example/sam")
	w.listWithTask(w.sam, "Mine", w.now.Add(-time.Minute))
	w.pass()
	if w.snd.n() != 1 || w.snd.calls[0].sub.UserID != w.sam.ID {
		t.Fatalf("calls: %+v", w.snd.calls)
	}
}

func TestNoDevicesMeansMarkedNotSentLater(t *testing.T) {
	w := newWorld(t)
	w.listWithTask(w.sam, "No phone yet", w.now.Add(-time.Minute))
	if w.pass() != 0 {
		t.Fatal("sent with no devices")
	}
	w.subscribe(w.sam, "https://push.example/phone") // turns notifications on afterwards
	if w.pass() != 0 {
		t.Fatal("an old reminder was announced after the fact")
	}
}

func TestGoneDeviceIsDropped(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/dead")
	w.subscribe(w.sam, "https://push.example/alive")
	w.snd.status["https://push.example/dead"] = 410
	w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
	if w.pass() != 1 {
		t.Fatal("the live device was not notified")
	}
	subs, _ := st.Subscriptions(ctx, w.sam.ID)
	if len(subs) != 1 || subs[0].Endpoint != "https://push.example/alive" {
		t.Fatalf("subscriptions after 410: %+v", subs)
	}
}

func TestTransientFailureRetriesThenGivesUp(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/flaky")
	w.snd.errFor["https://push.example/flaky"] = errors.New("network down")
	w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
	for i := 1; i <= 4; i++ {
		w.pass()
		if w.snd.n() != i {
			t.Fatalf("pass %d: %d attempts (should keep retrying)", i, w.snd.n())
		}
	}
	w.pass() // fifth failure: give up
	w.pass()
	if w.snd.n() != 5 {
		t.Fatalf("kept retrying forever: %d attempts, want 5", w.snd.n())
	}
	// And a recovery in between still delivers exactly once.
	w2 := newWorld(t)
	w2.subscribe(w2.sam, "https://push.example/flaky")
	w2.snd.errFor["https://push.example/flaky"] = errors.New("blip")
	w2.listWithTask(w2.sam, "y", w2.now.Add(-time.Minute))
	w2.pass()
	delete(w2.snd.errFor, "https://push.example/flaky")
	if w2.pass() != 1 || w2.pass() != 0 {
		t.Fatal("did not deliver exactly once after the service recovered")
	}
}

func TestEditingTheTimeReArmsTheReminder(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
	w.pass()
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "remind_at", w.now.Add(time.Hour).UTC().Format(time.RFC3339)))
	if w.pass() != 0 {
		t.Fatal("fired before the new time")
	}
	w.now = w.now.Add(2 * time.Hour)
	if w.pass() != 1 {
		t.Fatal("did not fire again at the new time")
	}
}

func TestVeryOldReminderIsNotAnnounced(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.listWithTask(w.sam, "ancient", w.now.Add(-10*24*time.Hour))
	if w.pass() != 0 {
		t.Fatal("announced a reminder from ten days ago")
	}
}

func TestSnoozeMovesTheTimeAndReArms(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
	w.pass()

	until := w.now.Add(10 * time.Minute)
	if err := st.SnoozeReminder(ctx, w.sam.ID, sc.rem, until); err != nil {
		t.Fatal(err)
	}
	if w.pass() != 0 {
		t.Fatal("fired during the snooze")
	}
	w.now = until.Add(time.Second)
	if w.pass() != 1 {
		t.Fatal("did not fire after the snooze")
	}
	// The snooze is a normal edit: another device would receive the new time.
	var raw []byte
	rawDB.QueryRow(`SELECT fields FROM entities WHERE id=$1`, sc.rem).Scan(&raw)
	if !strings.Contains(string(raw), until.UTC().Format(time.RFC3339)) {
		t.Fatalf("the stored reminder was not updated: %s", raw)
	}
	// Someone else's reminder cannot be snoozed.
	kim := w.user("kim")
	if err := st.SnoozeReminder(ctx, kim.ID, sc.rem, until); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("snoozing another person's reminder: %v", err)
	}
}

func TestDoneCompletesTheTaskAndStopsReminders(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "x", w.now.Add(-time.Minute))
	if err := st.CompleteReminderTask(ctx, w.sam.ID, sc.rem); err != nil {
		t.Fatal(err)
	}
	if w.pass() != 0 {
		t.Fatal("a completed task still reminded")
	}
	var raw []byte
	rawDB.QueryRow(`SELECT fields FROM entities WHERE type='task' AND id=$1`, sc.task).Scan(&raw)
	if !strings.Contains(string(raw), `"completed"`) || !strings.Contains(string(raw), `"value": true`) && !strings.Contains(string(raw), `"value":true`) {
		t.Fatalf("task not completed: %s", raw)
	}
}

func TestViewerCannotCompleteAnotherPersonsTask(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	sc := w.listWithTask(w.sam, "x", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	kc, _ := hlc.New("kimphone")
	rem := uuid.NewString()
	res, _ := st.Push(ctx, kim.ID, []merge.Change{{Type: merge.TypeReminder, ID: rem, Fields: map[string]merge.FieldState{
		"task_id": {Value: jv(sc.task), Stamp: kc.Now()}, "remind_at": {Value: jv(w.now.UTC().Format(time.RFC3339)), Stamp: kc.Now()}}}})
	if !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if err := st.CompleteReminderTask(ctx, kim.ID, rem); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("a viewer completed a task: %v", err)
	}
}

func TestAReadOnlyMemberIsNotOfferedADoneButton(t *testing.T) {
	// Completing a task is an edit a viewer may not make; the button would only
	// fail. Their own reminder (and Snooze) still works.
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	w.subscribe(w.sam, "https://push.example/sam")
	sc := w.listWithTask(w.sam, "Shared", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	kc, _ := hlc.New("kimphone")
	res, _ := st.Push(ctx, kim.ID, []merge.Change{{Type: merge.TypeReminder, ID: uuid.NewString(), Fields: map[string]merge.FieldState{
		"task_id":   {Value: jv(sc.task), Stamp: kc.Now()},
		"remind_at": {Value: jv(w.now.Add(time.Hour).UTC().Format(time.RFC3339)), Stamp: kc.Now()},
	}}})
	if !res[0].OK {
		t.Fatal(res[0].Error)
	}
	w.now = w.now.Add(2 * time.Hour)
	w.pass()
	seen := map[string]bool{}
	for _, c := range w.snd.calls {
		seen[c.sub.UserID] = true
		viewer := c.sub.UserID == kim.ID
		if c.payload.NoDone != viewer {
			t.Errorf("noDone=%v for user viewer=%v: a viewer must lose Done, the owner must keep it", c.payload.NoDone, viewer)
		}
		if c.payload.ID == "" {
			t.Error("Snooze needs the reminder id")
		}
	}
	if !seen[kim.ID] || !seen[w.sam.ID] {
		t.Fatalf("both people should have been notified: %v", seen)
	}
}

func TestAnOperatorKeepsTheDoneButtonAndItWorks(t *testing.T) {
	// An operator may tick tasks off, so the Done button on their reminder is offered (unlike a viewer's) and the
	// server completes the task for them. The same push path enforces what else they may not do.
	w := newWorld(t)
	oscar := w.user("oscar")
	w.subscribe(oscar, "https://push.example/oscar")
	sc := w.listWithTask(w.sam, "Shared", w.now.Add(time.Hour))
	if err := st.SetMember(ctx, w.sam.ID, sc.list, oscar.ID, "operator"); err != nil {
		t.Fatal(err)
	}
	oc, _ := hlc.New("oscarphone")
	rid := uuid.NewString()
	res, _ := st.Push(ctx, oscar.ID, []merge.Change{{Type: merge.TypeReminder, ID: rid, Fields: map[string]merge.FieldState{
		"task_id":   {Value: jv(sc.task), Stamp: oc.Now()},
		"remind_at": {Value: jv(w.now.Add(time.Hour).UTC().Format(time.RFC3339)), Stamp: oc.Now()},
	}}})
	if !res[0].OK {
		t.Fatal(res[0].Error)
	}
	w.now = w.now.Add(2 * time.Hour)
	w.pass()
	var offered bool
	for _, c := range w.snd.calls {
		if c.sub.UserID == oscar.ID {
			offered = true
			if c.payload.NoDone {
				t.Error("an operator lost the Done button")
			}
		}
	}
	if !offered {
		t.Fatal("the operator was not notified")
	}
	if err := st.CompleteReminderTask(ctx, oscar.ID, rid); err != nil {
		t.Fatalf("Done for an operator: %v", err)
	}
	r, _ := st.Pull(ctx, oscar.ID, nil)
	var done bool
	for _, e := range r.Entities {
		if e.ID == sc.task {
			_ = json.Unmarshal(e.Fields["completed"].Value, &done)
		}
	}
	if !done {
		t.Fatal("Done did not complete the task")
	}
}

func TestSubscriptionFollowsWhoeverSignsInOnADevice(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(w.sam, "https://push.example/shared-device")
	w.subscribe(kim, "https://push.example/shared-device") // Kim signs in on the same browser
	if s, _ := st.Subscriptions(ctx, w.sam.ID); len(s) != 0 {
		t.Fatal("Sam still receives notifications on a device Kim now uses")
	}
	if s, _ := st.Subscriptions(ctx, kim.ID); len(s) != 1 {
		t.Fatal("Kim's registration is missing")
	}
	if err := st.DeleteSubscription(ctx, w.sam.ID, "https://push.example/shared-device"); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.Subscriptions(ctx, kim.ID); len(s) != 1 {
		t.Fatal("Sam deleted Kim's registration")
	}
}

// ---- repeating reminders, preferences, acknowledgement ----

func (w *world) field(rem, name string) string {
	w.t.Helper()
	var v sql.NullString
	if err := rawDB.QueryRow(`SELECT fields->$2->>'value' FROM entities WHERE type='reminder' AND id=$1`, rem, name).Scan(&v); err != nil {
		w.t.Fatal(err)
	}
	return v.String
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func TestRepeatingReminderFiresThenMovesToItsNextTime(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := w.now.Add(-time.Minute)
	sc := w.listWithTask(w.sam, "Take pills", at)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))

	if w.pass() != 1 {
		t.Fatal("the due occurrence was not announced")
	}
	if got, want := w.field(sc.rem, "remind_at"), rfc(at.Add(24*time.Hour)); got != want {
		t.Fatalf("next time = %s, want %s", got, want)
	}
	if got := w.field(sc.rem, "last_due"); got != rfc(at) {
		t.Fatalf("last_due = %s, want the occurrence that fired (%s)", got, rfc(at))
	}
	if w.pass() != 0 {
		t.Fatal("re-announced the same occurrence")
	}
	w.now = w.now.Add(24 * time.Hour)
	if w.pass() != 1 {
		t.Fatal("tomorrow's occurrence did not fire")
	}
	if got, want := w.field(sc.rem, "remind_at"), rfc(at.Add(48*time.Hour)); got != want {
		t.Fatalf("after two days next = %s, want %s", got, want)
	}
}

func TestMonthlyReminderKeepsItsDayInShortMonths(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	jan31 := time.Date(2026, 1, 31, 14, 0, 0, 0, time.UTC)
	w.now = jan31.Add(time.Minute)
	sc := w.listWithTask(w.sam, "Rent", jan31)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "monthly", "tz", "UTC"))

	w.pass()
	if got := w.field(sc.rem, "remind_at"); got != "2026-02-28T14:00:00Z" {
		t.Fatalf("February = %s", got)
	}
	w.now = time.Date(2026, 2, 28, 14, 1, 0, 0, time.UTC)
	w.pass()
	if got := w.field(sc.rem, "remind_at"); got != "2026-03-31T14:00:00Z" {
		t.Fatalf("March = %s, want it back on the 31st (no drift)", got)
	}
}

func TestEditingARepeatingReminderResetsItsAnchor(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	jan31 := time.Date(2026, 1, 31, 14, 0, 0, 0, time.UTC)
	w.now = jan31.Add(time.Minute)
	sc := w.listWithTask(w.sam, "Rent", jan31)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "monthly", "tz", "UTC"))
	w.pass() // now Feb 28, anchored on the 31st
	// The person moves it to the 15th of March.
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "remind_at", "2026-03-15T14:00:00Z"))
	w.now = time.Date(2026, 3, 15, 14, 1, 0, 0, time.UTC)
	w.pass()
	if got := w.field(sc.rem, "remind_at"); got != "2026-04-15T14:00:00Z" {
		t.Fatalf("after the edit next = %s, want the 15th, not the old 31st", got)
	}
}

func TestQuietHoursHoldANotificationUntilTheyEnd(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.now = time.Date(2026, 11, 21, 4, 0, 0, 0, time.UTC) // 23:00 in New York
	if err := st.SaveSettings(ctx, w.sam.ID, store.Settings{PushEnabled: true, QuietStart: "22:00", QuietEnd: "07:00", TZ: "America/New_York", SnoozeMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	w.listWithTask(w.sam, "Midnight thought", w.now.Add(-time.Minute))
	if w.pass() != 0 {
		t.Fatal("sent during quiet hours")
	}
	w.now = time.Date(2026, 11, 21, 12, 1, 0, 0, time.UTC) // 07:01 local
	if w.pass() != 1 {
		t.Fatal("not sent once quiet hours ended")
	}
}

func TestNotificationsOffStillAdvanceRepeatsButSendNothing(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	if err := st.SaveSettings(ctx, w.sam.ID, store.Settings{PushEnabled: false, SnoozeMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	at := w.now.Add(-time.Minute)
	once := w.listWithTask(w.sam, "Once", at)
	rep := w.listWithTask(w.sam, "Daily", at)
	w.push(w.sam, w.change(merge.TypeReminder, rep.rem, "repeat", "daily", "tz", "UTC"))
	if w.pass() != 0 || w.snd.n() != 0 {
		t.Fatal("sent a notification although they are switched off")
	}
	if got := w.field(rep.rem, "remind_at"); got != rfc(at.Add(24*time.Hour)) {
		t.Fatalf("the repeating reminder did not move on: %s", got)
	}
	// Switching them back on must not suddenly announce what was silenced.
	if err := st.SaveSettings(ctx, w.sam.ID, store.Settings{PushEnabled: true, SnoozeMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	if w.pass() != 0 {
		t.Fatal("announced a reminder that was handled while notifications were off")
	}
	_ = once
}

func TestAnAcknowledgedReminderIsNotAnnounced(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := rfc(w.now.Add(-time.Minute))
	sc := w.listWithTask(w.sam, "Already seen", w.now.Add(-time.Minute))
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "acked_for", at))
	if w.pass() != 0 {
		t.Fatal("announced something the person had already acknowledged in the app")
	}
}

func TestSnoozingARepeatingReminderKeepsTheScheduleAndAddsAOneOff(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	at := w.now.Add(-time.Minute)
	sc := w.listWithTask(w.sam, "Take pills", at)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "daily", "tz", "UTC"))
	w.pass() // fires and moves to tomorrow
	tomorrow := w.field(sc.rem, "remind_at")

	if err := st.SnoozeReminder(ctx, w.sam.ID, sc.rem, w.now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := w.field(sc.rem, "remind_at"); got != tomorrow {
		t.Fatalf("snoozing moved the series: %s -> %s", tomorrow, got)
	}
	var n int
	if err := rawDB.QueryRow(`SELECT count(*) FROM entities WHERE type='reminder' AND fields->'task_id'->>'value'=$1`, sc.task).Scan(&n); err != nil || n != 2 {
		t.Fatalf("reminders on the task = %d (%v), want the series plus one snooze", n, err)
	}
	w.now = w.now.Add(11 * time.Minute)
	if w.pass() != 1 {
		t.Fatal("the snoozed reminder did not fire")
	}
}

func TestSettingsAreValidatedAndDefaulted(t *testing.T) {
	w := newWorld(t)
	got, err := st.Settings(ctx, w.sam.ID)
	if err != nil || got != store.DefaultSettings {
		t.Fatalf("defaults = %+v (%v)", got, err)
	}
	for name, bad := range map[string]store.Settings{
		"half a quiet window": {PushEnabled: true, QuietStart: "22:00", SnoozeMinutes: 10},
		"not a time":          {PushEnabled: true, QuietStart: "late", QuietEnd: "07:00", SnoozeMinutes: 10},
		"empty window":        {PushEnabled: true, QuietStart: "22:00", QuietEnd: "22:00", SnoozeMinutes: 10},
		"snooze of zero":      {PushEnabled: true, SnoozeMinutes: 0},
		"snooze beyond a day": {PushEnabled: true, SnoozeMinutes: 1441},
	} {
		if err := st.SaveSettings(ctx, w.sam.ID, bad); !errors.Is(err, store.ErrBadRequest) {
			t.Errorf("%s: err = %v, want a bad-request error", name, err)
		}
	}
	want := store.Settings{PushEnabled: false, QuietStart: "21:30", QuietEnd: "06:45", TZ: "America/New_York", SnoozeMinutes: 30, DigestEnabled: false, DigestTime: "07:00"}
	if err := st.SaveSettings(ctx, w.sam.ID, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Settings(ctx, w.sam.ID); got != want {
		t.Fatalf("saved %+v, read back %+v", want, got)
	}
}

func TestRepeatOnNamedDaysFollowsThem(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	fri := time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC) // a Friday
	w.now = fri.Add(time.Minute)
	sc := w.listWithTask(w.sam, "Gym", fri)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "weekly", "tz", "UTC", "repeat_days", []int{1, 3, 5}))

	for _, want := range []string{"2026-11-23T14:00:00Z", "2026-11-25T14:00:00Z", "2026-11-27T14:00:00Z"} { // Mon, Wed, Fri
		if w.pass() != 1 {
			t.Fatalf("did not announce before %s", want)
		}
		if got := w.field(sc.rem, "remind_at"); got != want {
			t.Fatalf("next = %s, want %s", got, want)
		}
		at, _ := time.Parse(time.RFC3339, want)
		w.now = at.Add(time.Minute)
	}
}

func TestMonthlyOnNamedDaysIncludingTheLastDay(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	first := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	w.now = first.Add(time.Minute)
	sc := w.listWithTask(w.sam, "Bills", first)
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, "repeat", "monthly", "tz", "UTC", "repeat_days", []int{1, 15, -1}))
	for _, want := range []string{"2026-01-15T09:00:00Z", "2026-01-31T09:00:00Z", "2026-02-01T09:00:00Z", "2026-02-15T09:00:00Z", "2026-02-28T09:00:00Z", "2026-03-01T09:00:00Z"} {
		w.pass()
		if got := w.field(sc.rem, "remind_at"); got != want {
			t.Fatalf("next = %s, want %s", got, want)
		}
		at, _ := time.Parse(time.RFC3339, want)
		w.now = at.Add(time.Minute)
	}
}

// ---- time zones ----

func (w *world) followReminder(sc scene, repeat, wall, tz string, days ...int) {
	w.t.Helper()
	kv := []any{"repeat", repeat, "tz", tz, "tz_mode", "follow", "wall", wall}
	if len(days) > 0 {
		kv = append(kv, "repeat_days", days)
	}
	w.push(w.sam, w.change(merge.TypeReminder, sc.rem, kv...))
}

func TestAFollowingReminderMovesOnInTheZoneThePersonIsNowIn(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.now = time.Date(2026, 11, 20, 14, 1, 0, 0, time.UTC)
	// Made in New York (09:00 = 14:00Z), but the person has since moved to London.
	sc := w.listWithTask(w.sam, "Pills", time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC))
	w.followReminder(sc, "daily", "09:00", "America/New_York")
	if _, err := st.SetZone(ctx, w.sam.ID, "Europe/London", w.now); err != nil {
		t.Fatal(err)
	}
	if w.pass() != 1 {
		t.Fatal("the due occurrence was not announced")
	}
	if got := w.field(sc.rem, "remind_at"); got != "2026-11-21T09:00:00Z" {
		t.Fatalf("next = %s, want 09:00 in London tomorrow", got)
	}
}

func TestFixedAndOlderRemindersStayOnTheirOwnZone(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.now = time.Date(2026, 11, 20, 14, 1, 0, 0, time.UTC)
	fixed := w.listWithTask(w.sam, "Fixed", time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC))
	w.push(w.sam, w.change(merge.TypeReminder, fixed.rem, "repeat", "daily", "tz", "America/New_York", "tz_mode", "fixed"))
	legacy := w.listWithTask(w.sam, "Legacy", time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC))
	w.push(w.sam, w.change(merge.TypeReminder, legacy.rem, "repeat", "daily", "tz", "America/New_York")) // no tz_mode
	if _, err := st.SetZone(ctx, w.sam.ID, "Asia/Tokyo", w.now); err != nil {
		t.Fatal(err)
	}
	w.pass()
	for _, id := range []string{fixed.rem, legacy.rem} {
		if got := w.field(id, "remind_at"); got != "2026-11-21T14:00:00Z" {
			t.Fatalf("a reminder tied to New York moved to %s after the person went to Tokyo", got)
		}
	}
}

func TestChangingZoneReTimesPendingFollowingReminders(t *testing.T) {
	w := newWorld(t)
	w.now = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	sc := w.listWithTask(w.sam, "Pills", time.Date(2026, 11, 21, 14, 0, 0, 0, time.UTC)) // 9:00 New York tomorrow
	w.followReminder(sc, "daily", "09:00", "America/New_York")
	oneOff := w.listWithTask(w.sam, "One off", time.Date(2026, 11, 21, 14, 0, 0, 0, time.UTC))

	changed, err := st.SetZone(ctx, w.sam.ID, "Europe/London", w.now)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := w.field(sc.rem, "remind_at"); got != "2026-11-21T09:00:00Z" {
		t.Fatalf("a following reminder is at %s, want 09:00 London", got)
	}
	if got := w.field(oneOff.rem, "remind_at"); got != "2026-11-21T14:00:00Z" {
		t.Fatalf("a one-off reminder moved to %s: it is an exact moment and must not", got)
	}
	if changed, _ := st.SetZone(ctx, w.sam.ID, "Europe/London", w.now); changed {
		t.Fatal("reporting the same zone again reported a change")
	}
	if _, err := st.SetZone(ctx, w.sam.ID, "Mars/Olympus", w.now); !errors.Is(err, store.ErrBadRequest) {
		t.Fatalf("an unknown zone: %v", err)
	}
}

func TestQuietHoursFollowTheReportedZone(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.now = time.Date(2026, 11, 21, 4, 0, 0, 0, time.UTC) // 23:00 New York, 04:00 London
	if err := st.SaveSettings(ctx, w.sam.ID, store.Settings{PushEnabled: true, QuietStart: "22:00", QuietEnd: "07:00", TZ: "America/New_York", SnoozeMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	w.listWithTask(w.sam, "Night", w.now.Add(-time.Minute))
	if w.pass() != 0 {
		t.Fatal("sent during quiet hours in New York")
	}
	// The person flies to Tokyo, where it is 13:00: not quiet.
	if _, err := st.SetZone(ctx, w.sam.ID, "Asia/Tokyo", w.now); err != nil {
		t.Fatal(err)
	}
	if w.pass() != 1 {
		t.Fatal("still held back after the zone changed to one where it is daytime")
	}
}

// ---- subtasks ----

func TestAReminderOnASubtaskFiresWithItsTitleAndParent(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	sc := w.listWithTask(w.sam, "Costco trip", w.now.Add(time.Hour)) // the parent (its own reminder is in the future)
	sub, rem := uuid.NewString(), uuid.NewString()
	w.push(w.sam,
		w.change(merge.TypeTask, sub, "list_id", sc.list, "parent_id", sc.task, "title", "Butter", "position", "V", "due_date", "2026-12-24"),
		w.change(merge.TypeReminder, rem, "task_id", sub, "remind_at", rfc(w.now.Add(-time.Minute))),
	)
	if w.pass() != 1 {
		t.Fatal("a due reminder on a subtask was not announced")
	}
	p := w.snd.calls[0].payload
	if p.Title != "Butter" || !strings.Contains(p.Body, "Groceries › Costco trip") || !strings.Contains(p.Body, "due 2026-12-24") || p.ID != rem {
		t.Fatalf("payload = %+v", p)
	}
	// Finishing the subtask silences a later reminder on it, as for any task.
	later, rem2 := uuid.NewString(), uuid.NewString()
	w.push(w.sam,
		w.change(merge.TypeTask, later, "list_id", sc.list, "parent_id", sc.task, "title", "Eggs", "position", "W", "completed", true),
		w.change(merge.TypeReminder, rem2, "task_id", later, "remind_at", rfc(w.now.Add(-time.Minute))),
	)
	if w.pass() != 0 {
		t.Fatal("announced a reminder on a finished subtask")
	}
}
