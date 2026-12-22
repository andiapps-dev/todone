package store

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

// The Done button on a reminder notification must do what ticking in the app does. These are the app's scenarios
// (web/tests/completecases.test.ts runs the same file).
type tickCases struct {
	Today string
	Cases []struct {
		Name  string
		Tick  string
		Tasks []struct {
			Key, Parent, Repeat, Due, Until string
			Every                           int
			Done, Deleted                   bool
		}
		Expect map[string]struct {
			Done bool
			Due  string
		}
	}
}

func TestTickingFromTheServerFollowsTheSameRulesAsTheApp(t *testing.T) {
	raw, err := os.ReadFile("../../web/testdata/complete-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file tickCases
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) < 10 {
		t.Fatalf("only %d cases were read", len(file.Cases))
	}
	noon, _ := time.Parse(time.RFC3339, file.Today+"T12:00:00Z")

	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			f := newTickFixture(t, noon)
			ids := map[string]string{}
			for _, task := range c.Tasks {
				ids[task.Key] = newID()
			}
			for _, task := range c.Tasks {
				var parent any
				if task.Parent != "" {
					parent = ids[task.Parent]
				}
				kv := []any{"parent_id", parent, "completed", task.Done}
				if task.Repeat != "" {
					kv = append(kv, "repeat", task.Repeat, "repeat_every", max(task.Every, 1))
				}
				if task.Until != "" {
					kv = append(kv, "repeat_until", task.Until)
				}
				if task.Due != "" {
					kv = append(kv, "due_date", task.Due)
				}
				f.add(ids[task.Key], task.Key, kv...)
				if task.Deleted {
					f.set(merge.TypeTask, ids[task.Key], "deleted", true)
				}
			}
			f.done(ids[c.Tick])
			for key, want := range c.Expect {
				got := f.task(ids[key])
				if got.Completed != want.Done || (want.Due != "" && got.Due != want.Due) {
					t.Errorf("%s: done=%v due=%q, want done=%v due=%q", key, got.Completed, got.Due, want.Done, want.Due)
				}
			}
		})
	}
}

func TestDoneOnASecondDeviceDoesNotSkipARepeatingTasksTurn(t *testing.T) {
	f := newTickFixture(t, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC))
	bins := newID()
	f.add(bins, "Bins", "parent_id", nil, "repeat", "weekly", "repeat_every", 1, "due_date", "2026-11-25")
	f.done(bins)
	f.done(bins)
	if got := f.task(bins); got.Due != "2026-12-02" || got.LastDone != "2026-11-25" || got.Completed {
		t.Fatalf("%+v", got)
	}
}

func TestDoneMovesThePersonsRemindersOnWithARepeatingTask(t *testing.T) {
	f := newTickFixture(t, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC))
	f.zone("America/New_York")
	bins := newID()
	f.add(bins, "Bins", "parent_id", nil, "repeat", "weekly", "repeat_every", 1, "due_date", "2026-11-25")
	plain := f.remind(bins, "2026-11-25T12:00:00Z")                        // 7 am in New York
	onDue := f.remind(bins, "2026-11-25T14:30:00Z", "on_due", "09:30")     // "on the due day at 9:30"
	repeating := f.remind(bins, "2026-11-26T12:00:00Z", "repeat", "daily") // has its own schedule
	f.done(bins)
	for id, want := range map[string]string{plain: "2026-12-02T12:00:00Z", onDue: "2026-12-02T14:30:00Z", repeating: "2026-11-26T12:00:00Z"} {
		if got := f.remindAt(id); got != want {
			t.Errorf("reminder moved to %s, want %s", got, want)
		}
	}
}

func TestSomeoneWhoMayNotTickChangesNothing(t *testing.T) {
	f := newTickFixture(t, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC))
	bins := newID()
	f.add(bins, "Bins", "parent_id", nil, "repeat", "weekly", "repeat_every", 1, "due_date", "2026-11-25")
	kim := f.viewer()
	if err := f.s.CompleteTask(ctx, kim, f.list, bins); err != ErrForbidden {
		t.Fatalf("%v", err)
	}
	if got := f.task(bins); got.Due != "2026-11-25" || got.LastDone != "" {
		t.Fatalf("%+v", got)
	}
}

// tickFixture is one person's list, with "now" pinned so the dates in the scenarios hold.
type tickFixture struct {
	t    *testing.T
	s    *Store
	u    User
	d    *dev
	list string
	pos  int
}

func newTickFixture(t *testing.T, now time.Time) *tickFixture {
	t.Helper()
	s := requireDB(t)
	// The clocks that stamp changes are pinned too, the phone's a little behind the server's. On the real clock their
	// stamps are rejected as "too far in the future" once the pinned day is far enough in the past.
	phone, err := hlc.NewWithNow("phone", func() time.Time { return now.Add(-time.Hour) })
	if err != nil {
		t.Fatal(err)
	}
	f := &tickFixture{t: t, s: s, u: mkUser(t, s, "sam"), d: &dev{clock: phone}, list: newID()}
	srv, err := hlc.NewWithNow("srv", func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	old, oldSrv := s.now, s.srv
	s.now, s.srv = func() time.Time { return now }, srv
	t.Cleanup(func() { s.now, s.srv = old, oldSrv })
	mustOK(t, push(t, s, f.u, f.d.list(f.list, "L")))
	f.zone("UTC")
	return f
}

func (f *tickFixture) zone(tz string) {
	f.t.Helper()
	if _, err := f.s.SetZone(ctx, f.u.ID, tz, f.s.now()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *tickFixture) add(id, title string, kv ...any) {
	f.t.Helper()
	f.pos++
	all := append([]any{"list_id", f.list, "title", title, "position", "V" + string(rune('a'+f.pos))}, kv...)
	mustOK(f.t, push(f.t, f.s, f.u, f.d.change(merge.TypeTask, id, all...)))
}

func (f *tickFixture) set(typ, id string, kv ...any) {
	f.t.Helper()
	mustOK(f.t, push(f.t, f.s, f.u, f.d.change(typ, id, kv...)))
}

// done presses the notification's Done button for a task, by way of a reminder on it.
func (f *tickFixture) done(task string) {
	f.t.Helper()
	if err := f.s.CompleteTask(ctx, f.u.ID, f.list, task); err != nil {
		f.t.Fatal(err)
	}
}

func (f *tickFixture) remind(task, at string, kv ...any) string {
	f.t.Helper()
	id := newID()
	if len(kv) == 0 {
		id = merge.ReminderID(f.u.ID, task)
	}
	f.set(merge.TypeReminder, id, append([]any{"task_id", task, "remind_at", at}, kv...)...)
	return id
}

func (f *tickFixture) fields(typ, id string, into any) {
	f.t.Helper()
	var raw []byte
	if err := f.s.db.QueryRow(`SELECT (SELECT jsonb_object_agg(key, value->'value') FROM jsonb_each(fields)) FROM entities WHERE type=$1 AND id=$2`, typ, id).Scan(&raw); err != nil {
		f.t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		f.t.Fatal(err)
	}
}

type tickedTask struct {
	Completed bool   `json:"completed"`
	Due       string `json:"due_date"`
	LastDone  string `json:"last_done"`
}

func (f *tickFixture) task(id string) (out tickedTask) {
	f.t.Helper()
	f.fields(merge.TypeTask, id, &out)
	return out
}

func (f *tickFixture) remindAt(id string) string {
	f.t.Helper()
	var r struct {
		At string `json:"remind_at"`
	}
	f.fields(merge.TypeReminder, id, &r)
	return r.At
}

func (f *tickFixture) viewer() string {
	f.t.Helper()
	kim := mkUser(f.t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, f.list, kim.ID, "viewer"); err != nil {
		f.t.Fatal(err)
	}
	return kim.ID
}

// "Every day for the next 3 days, with 3 reminders each day at set times": a daily repeat ending on day 3, with three
// "on the due day" reminders. Each tick carries the day and all three reminders on; the last one finishes the task and
// leaves nothing to fire.
func TestEveryDayForThreeDaysWithThreeRemindersEachDay(t *testing.T) {
	f := newTickFixture(t, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC))
	f.zone("UTC")
	pills := newID()
	f.add(pills, "Pills", "parent_id", nil, "repeat", "daily", "repeat_every", 1, "due_date", "2026-11-25", "repeat_until", "2026-11-27")
	times := []string{"08:00", "13:00", "20:30"}
	var rems []string
	for _, c := range times {
		rems = append(rems, f.remind(pills, "2026-11-25T"+c+":00Z", "on_due", c))
	}
	for day, due := range []string{"2026-11-26", "2026-11-27"} {
		today := time.Date(2026, 11, 25+day, 12, 0, 0, 0, time.UTC) // each tick is on its own day
		f.s.now = func() time.Time { return today }
		f.done(pills)
		if got := f.task(pills); got.Completed || got.Due != due {
			t.Fatalf("after tick %d: %+v, want open and due %s", day+1, got, due)
		}
		for i, id := range rems {
			if got, want := f.remindAt(id), due+"T"+times[i]+":00Z"; got != want {
				t.Errorf("after tick %d, reminder %s is at %s, want %s", day+1, times[i], got, want)
			}
		}
	}
	last := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	f.s.now = func() time.Time { return last }
	f.done(pills) // the third day: nothing left to repeat
	if got := f.task(pills); !got.Completed || got.Due != "2026-11-27" {
		t.Fatalf("after the last tick: %+v, want done and still dated its last day", got)
	}
	for i, id := range rems {
		if got, want := f.remindAt(id), "2026-11-27T"+times[i]+":00Z"; got != want {
			t.Errorf("a finished task's reminder %s moved to %s, want it left at %s", times[i], got, want)
		}
	}
}
