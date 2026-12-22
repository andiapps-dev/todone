package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

func (f *fx) edit(t *testing.T, u User, d *dev, task string, kv ...any) {
	t.Helper()
	mustOK(t, push(t, f.s, u, d.change(merge.TypeTask, task, kv...)))
}

func (f *fx) history(t *testing.T, u User, task string) []HistoryEntry {
	t.Helper()
	h, err := f.s.History(ctx, u.ID, task, "")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	return h.Entries
}

// compact is a value as the database gives it back, without its spacing; "" for none.
func compact(v json.RawMessage) string {
	if v == nil {
		return ""
	}
	var b bytes.Buffer
	_ = json.Compact(&b, v)
	return b.String()
}

// said is each entry as "field old>new", newest first; of something under the task, "field(its title)", and of a
// move "@from>to", each "list" or "list/the task it was under" and "?" for one the reader is not told.
func said(es []HistoryEntry) string {
	var out []string
	for _, e := range es {
		field := e.Field
		if e.Sub != "" {
			field += "(" + e.Sub + ")"
		}
		line := fmt.Sprintf("%s %s>%s", field, compact(e.Old), compact(e.New))
		if e.Field == "moved" || e.Field == "moved_out" {
			line += " @" + placeSaid(e.From) + ">" + placeSaid(e.To)
		}
		out = append(out, line)
	}
	return strings.Join(out, "; ")
}

func wantSaid(t *testing.T, es []HistoryEntry, want ...string) {
	t.Helper()
	if got := said(es); got != strings.Join(want, "; ") {
		t.Errorf("history:\n got %s\nwant %s", got, strings.Join(want, "; "))
	}
}

func placeSaid(p *HistoryPlace) string {
	switch {
	case p == nil:
		return "?"
	case p.Under == "":
		return p.List
	}
	return p.List + "/" + p.Under
}

// pause lets the next stamp fall in a later millisecond, so "newest first" has one answer.
func pause() { time.Sleep(3 * time.Millisecond) }

func TestEveryRecordedFieldSaysWhatItWasAndWhatItBecame(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	wantSaid(t, f.history(t, f.u, id), `created >"Cake"`)
	cat := newID()
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeCategory, cat, "list_id", f.list, "name", "Food", "position", "V")))
	steps := []struct {
		kv   []any
		want string
	}{
		{[]any{"title", "Pie"}, `title "Cake">"Pie"`},
		{[]any{"description", "apple"}, `description "">"apple"`},
		{[]any{"completed", true}, `completed false>true`},
		{[]any{"completed", false}, `completed true>false`},
		{[]any{"due_date", "2031-05-04"}, `due_date null>"2031-05-04"`},
		{[]any{"assignee", f.u.ID}, `assignee null>"` + f.u.ID + `"`},
		{[]any{"category_id", cat}, `category_id null>"` + cat + `"`},
		{[]any{"important", true}, `important false>true`},
		{[]any{"on_top", true}, `on_top false>true`},
		{[]any{"url", "https://example.com"}, `url null>"https://example.com"`},
		{[]any{"repeat", "weekly", "repeat_every", 2}, `repeat null>{"days":[],"every":2,"until":null,"repeat":"weekly"}`},
		{[]any{"repeat_until", "2027-01-01"}, `repeat {"days":[],"every":2,"until":null,"repeat":"weekly"}>{"days":[],"every":2,"until":"2027-01-01","repeat":"weekly"}`},
		{[]any{"deleted", true, "trashed", true}, `deleted false>true`},
		{[]any{"deleted", false, "trashed", false}, `deleted true>false`},
	}
	for _, s := range steps {
		pause()
		before := len(f.history(t, f.u, id))
		f.edit(t, f.u, f.d, id, s.kv...)
		got := f.history(t, f.u, id)
		if len(got) != before+1 {
			t.Fatalf("%v added %d entries: %s", s.kv, len(got)-before, said(got))
		}
		if said(got[:1]) != s.want {
			t.Errorf("%v: got %s, want %s", s.kv, said(got[:1]), s.want)
		}
		if got[0].UserID != f.u.ID || got[0].Name != "Sam" || time.Since(got[0].At).Abs() > time.Minute {
			t.Errorf("who and when: %+v", got[0])
		}
	}
	h, _ := f.s.History(ctx, f.u.ID, id, "")
	if h.People[f.u.ID] != "Sam" || h.Next != "" {
		t.Errorf("people %v next %q", h.People, h.Next)
	}
}

func TestNothingIsRecordedForWhatDidNotChange(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	pause()
	// Dragging, an identical value, a resend and an edit that loses all leave the history alone.
	f.edit(t, f.u, f.d, id, "position", "Zz")
	f.edit(t, f.u, f.d, id, "title", "Cake", "completed", false, "important", false, "description", "")
	other := newDev(t, "dev2")
	old := other.change(merge.TypeTask, id, "title", "Too late")
	pause()
	c := f.d.change(merge.TypeTask, id, "title", "Pie")
	mustOK(t, push(t, f.s, f.u, c))
	mustOK(t, push(t, f.s, f.u, c))
	push(t, f.s, f.u, old)
	wantSaid(t, f.history(t, f.u, id), `title "Cake">"Pie"`, `created >"Cake"`)
}

func TestOnePersonsEditsToTitleOrNotesCloseTogetherReadAsOne(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	pause()
	f.edit(t, f.u, f.d, id, "description", "a")
	f.edit(t, f.u, f.d, id, "important", true) // another field in between does not split them
	f.edit(t, f.u, f.d, id, "description", "ab")
	got := f.history(t, f.u, id)
	if len(got) != 3 || !strings.Contains(said(got), `description "">"ab"`) {
		t.Fatalf("notes were not joined: %s", said(got))
	}
	// Put back what was there before: no entry at all.
	f.edit(t, f.u, f.d, id, "description", "")
	wantSaid(t, f.history(t, f.u, id), `important false>true`, `created >"Cake"`)
	// A tick and an untick are both kept.
	f.edit(t, f.u, f.d, id, "completed", true)
	f.edit(t, f.u, f.d, id, "completed", false)
	if got := f.history(t, f.u, id); len(got) != 4 {
		t.Errorf("tick and untick: %s", said(got))
	}
}

func TestEditsFarApartOrByAnotherPersonAreNotJoined(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, f.list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	pause()
	f.edit(t, f.u, f.d, id, "title", "One")
	pause()
	f.edit(t, kim, newDev(t, "kimdev"), id, "title", "Two")
	if got := f.history(t, f.u, id); len(got) != 3 || got[0].Name != "Kim" || got[1].Name != "Sam" {
		t.Fatalf("two people: %s", said(got))
	}
	// Six minutes on, Kim's next edit is its own.
	later := time.Now().Add(6 * time.Minute)
	f.s.now = func() time.Time { return later }
	mustOK(t, push(t, f.s, kim, merge.Change{Type: merge.TypeTask, ID: id, Fields: map[string]merge.FieldState{
		"title": {Value: jv("Three"), Stamp: hlc.Stamp(fmt.Sprintf("%013x-0000-kimdev", later.UnixMilli()))}}}))
	if got := f.history(t, f.u, id); len(got) != 4 {
		t.Errorf("joined across 6 minutes: %s", said(got))
	}
}

func TestATickOfARepeatingTaskIsOneEntry(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Bins", nil, "due_date", "2031-05-05", "repeat", "weekly")
	pause()
	f.edit(t, f.u, f.d, id, "due_date", "2031-05-12", "last_done", "2031-05-05", "completed", false)
	got := f.history(t, f.u, id)
	wantSaid(t, got, `ticked "2031-05-05">"2031-05-12"`, `created >"Bins"`)
	// Undoing puts the date back: that is a change of date, not another tick.
	pause()
	f.edit(t, f.u, f.d, id, "due_date", "2031-05-05", "last_done", nil)
	if got := f.history(t, f.u, id); got[0].Field != "due_date" {
		t.Errorf("undo: %s", said(got))
	}
}

func TestAnOfflineChangeIsDatedWhenItWasMadeButNeverInTheFuture(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	at := func(when time.Time, field string, v any) {
		mustOK(t, push(t, f.s, f.u, merge.Change{Type: merge.TypeTask, ID: id, Fields: map[string]merge.FieldState{
			field: {Value: jv(v), Stamp: hlc.Stamp(fmt.Sprintf("%013x-0000-phone", when.UnixMilli()))}}}))
	}
	earlier := time.Now().Add(-48 * time.Hour)
	at(earlier, "important", true)
	at(time.Now().Add(2*time.Hour), "on_top", true)
	got := f.history(t, f.u, id)
	if got[0].Field != "on_top" || got[0].At.After(time.Now().Add(time.Second)) {
		t.Errorf("a fast clock: %+v", got[0])
	}
	if got[len(got)-1].Field != "important" || got[len(got)-1].At.UnixMilli() != earlier.UnixMilli() {
		t.Errorf("made offline: %s", said(got))
	}
}

func TestHistoryIsForThoseWhoCanSeeTheList(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	kim := mkUser(t, f.s, "kim")
	for _, task := range []string{id, newID()} {
		if _, err := f.s.History(ctx, kim.ID, task, ""); !errors.Is(err, ErrNotFound) {
			t.Errorf("stranger: %v", err)
		}
	}
	// Added later, a viewer sees what happened before they joined.
	if err := f.s.SetMember(ctx, f.u.ID, f.list, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	wantSaid(t, f.history(t, kim, id), `created >"Cake"`)
	if err := f.s.RemoveMember(ctx, f.u.ID, f.list, kim.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.History(ctx, kim.ID, id, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed member: %v", err)
	}
}

// moveTo does what the app's move does: a copy that names the original, and the original deleted.
func (f *fx) moveTo(t *testing.T, u User, from, list string, parent any) string {
	t.Helper()
	pause()
	id := newID()
	c := f.d.task(id, list, "Cake", "V", parent)
	c.Fields["moved_from"] = merge.FieldState{Value: jv(from), Stamp: f.d.clock.Now()}
	mustOK(t, push(t, f.s, u, c, f.d.change(merge.TypeTask, from, "deleted", true)))
	return id
}

func TestAMovedTaskKeepsItsHistory(t *testing.T) {
	f := newFx(t)
	first := f.add(t, "Cake", nil)
	pause()
	f.edit(t, f.u, f.d, first, "important", true)
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))
	second := f.moveTo(t, f.u, first, other, nil)
	parent := newID()
	mustOK(t, push(t, f.s, f.u, f.d.task(parent, other, "Party", "B", nil)))
	third := f.moveTo(t, f.u, second, other, parent) // nesting is a move too

	got := f.history(t, f.u, third)
	wantSaid(t, got, "moved > @"+other+">"+other+"/Party", "moved > @"+f.list+">"+other, `important false>true`, `created >"Cake"`)

	// Someone on the list it is in now, but not the one it came from, is not told what happened there.
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, other, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	wantSaid(t, f.history(t, kim, third), "moved > @"+other+">"+other+"/Party", "moved > @?>"+other)
}

func TestUndoingAMoveLeavesTheOriginalsHistoryReadable(t *testing.T) {
	f := newFx(t)
	first := f.add(t, "Cake", nil)
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))
	copyID := f.moveTo(t, f.u, first, other, nil)
	pause()
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, copyID, "deleted", true), f.d.change(merge.TypeTask, first, "deleted", false)))
	wantSaid(t, f.history(t, f.u, first), `deleted true>false`, `deleted false>true`, `created >"Cake"`)
}

func TestMovedFromSomeoneElsesTaskTellsNothing(t *testing.T) {
	f := newFx(t)
	secret := f.add(t, "Secret", nil)
	eve := mkUser(t, f.s, "eve")
	d := newDev(t, "eve1")
	list, task := newID(), newID()
	mustOK(t, push(t, f.s, eve, d.list(list, "Eve")))
	c := d.task(task, list, "Mine", "V", nil)
	c.Fields["moved_from"] = merge.FieldState{Value: jv(secret), Stamp: d.clock.Now()}
	gone := d.task(newID(), list, "Nothing", "W", nil)
	gone.Fields["moved_from"] = merge.FieldState{Value: jv(newID()), Stamp: d.clock.Now()}
	mustOK(t, push(t, f.s, eve, c, gone))
	wantSaid(t, f.history(t, eve, task), `created >"Mine"`)
}

func TestHistoryComesAPageAtATime(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	for i := 0; i < HistoryPage+5; i++ {
		f.edit(t, f.u, f.d, id, "important", i%2 == 0)
	}
	first, err := f.s.History(ctx, f.u.ID, id, "")
	if err != nil || len(first.Entries) != HistoryPage || first.Next == "" {
		t.Fatalf("first page: %d %q %v", len(first.Entries), first.Next, err)
	}
	rest, err := f.s.History(ctx, f.u.ID, id, first.Next)
	if err != nil || len(rest.Entries) != 6 || rest.Next != "" {
		t.Fatalf("second page: %d %q %v", len(rest.Entries), rest.Next, err)
	}
	seen := map[int64]bool{}
	for _, e := range append(first.Entries, rest.Entries...) {
		seen[e.ID] = true
	}
	if len(seen) != HistoryPage+6 {
		t.Errorf("pages overlap: %d distinct", len(seen))
	}
	for _, bad := range []string{"x", "1", "a.b"} {
		if _, err := f.s.History(ctx, f.u.ID, id, bad); !errors.Is(err, ErrBadRequest) {
			t.Errorf("cursor %q: %v", bad, err)
		}
	}
}

func TestHistoryOlderThanAYearIsRemoved(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Cake", nil)
	inDays(f, 364)
	if n, err := f.s.PurgeHistory(ctx); err != nil || n != 0 {
		t.Fatalf("after 364 days: %d %v", n, err)
	}
	inDays(f, 366)
	if n, err := f.s.PurgeHistory(ctx); err != nil || n != 1 {
		t.Fatalf("after 366 days: %d %v", n, err)
	}
	wantSaid(t, f.history(t, f.u, id))
}

func TestEmptyingTheTrashErasesTheHistoryBehindTheTaskToo(t *testing.T) {
	f := newFx(t)
	kept := f.add(t, "Kept", nil)
	first := f.add(t, "Cake", nil)
	second := f.moveTo(t, f.u, first, f.list, f.add(t, "Party", nil))
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, second, "deleted", true, "trashed", true)))
	inDays(f, 31)
	if _, err := f.s.PurgeTrash(ctx); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, err := queryStrings(ctx, f.s.db, `SELECT task_id::text FROM task_history`)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range rows {
		if id == first || id == second {
			left = append(left, id)
		}
	}
	if len(left) != 0 {
		t.Errorf("%d entries of the emptied task are left", len(left))
	}
	wantSaid(t, f.history(t, f.u, kept), `created >"Kept"`)
	var raw json.RawMessage
	if err := f.s.db.QueryRow(`SELECT fields FROM entities WHERE id=$1`, second).Scan(&raw); err != nil || strings.Contains(string(raw), "moved_from") {
		t.Errorf("stub: %s %v", raw, err)
	}
}

func reminderSaid(es []HistoryEntry) []HistoryEntry {
	var out []HistoryEntry
	for _, e := range es {
		if e.Field == "reminder" {
			out = append(out, e)
		}
	}
	return out
}

func remindState(at string) string { return `{"at":"` + at + `","days":[],"onDue":"","repeat":""}` }

func TestARemindersChangesAreItsOwnersAlone(t *testing.T) {
	f := newFx(t)
	task := f.add(t, "Cake", nil)
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, f.list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	rem := merge.ReminderID(f.u.ID, task)
	one, two := "2031-05-04T09:00:00Z", "2031-05-05T09:00:00Z"
	set := func(kv ...any) {
		pause()
		mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeReminder, rem, kv...)))
	}
	set("task_id", task, "remind_at", one)
	set("remind_at", two)
	set("acked_for", two) // "Got it" changes nothing that shows
	set("deleted", true)
	set("deleted", false)                   // undo
	set("deleted", true)                    //
	set("deleted", false, "remind_at", one) // set again

	got := reminderSaid(f.history(t, f.u, task))
	wantSaid(t, got,
		"reminder null>"+remindState(one),
		"reminder "+remindState(two)+">null",
		"reminder null>"+remindState(two),
		"reminder "+remindState(two)+">null",
		"reminder "+remindState(one)+">"+remindState(two),
		"reminder null>"+remindState(one))
	if theirs := reminderSaid(f.history(t, kim, task)); len(theirs) != 0 {
		t.Errorf("someone else reads them: %s", said(theirs))
	}
	// Paging keeps to the reader's own as well.
	h, err := f.s.History(ctx, kim.ID, task, fmt.Sprintf("%d.%d", time.Now().Add(time.Hour).UnixMicro(), 1))
	if err != nil || len(reminderSaid(h.Entries)) != 0 || len(h.Entries) != 1 {
		t.Errorf("kim's page: %s %v", said(h.Entries), err)
	}
}

func TestWhatRemindersDoByThemselvesIsNotHistory(t *testing.T) {
	f := newFx(t)
	task := f.add(t, "Bins", nil, "due_date", "2031-05-05")
	rem := merge.ReminderID(f.u.ID, task)
	set := func(id string, kv ...any) {
		pause()
		mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeReminder, id, kv...)))
	}
	count := func() int { return len(reminderSaid(f.history(t, f.u, task))) }

	// "On the due day" follows the date; choosing another time of day is the person's.
	set(rem, "task_id", task, "remind_at", nil, "on_due", "07:00", "tz", "America/New_York")
	set(rem, "remind_at", "2031-05-05T11:00:00Z")
	set(rem, "remind_at", "2031-05-06T11:00:00Z")
	if count() != 1 {
		t.Fatalf("following the date: %s", said(f.history(t, f.u, task)))
	}
	set(rem, "on_due", "08:00", "remind_at", "2031-05-06T12:00:00Z")
	if count() != 2 {
		t.Errorf("a new time of day: %d", count())
	}

	// A daily reminder moving on, and being re-timed for another zone.
	daily := newID()
	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	set(daily, "task_id", task, "remind_at", past, "repeat", "daily", "tz", "America/New_York", "tz_mode", "follow", "wall", "09:00")
	before := count()
	if err := f.s.AdvanceReminder(ctx, DueReminder{ID: daily, OwnerID: f.u.ID, At: past, Repeat: "daily", Mode: "follow", Wall: "09:00", TZ: "America/New_York"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SetZone(ctx, f.u.ID, "Asia/Tokyo", time.Now()); err != nil {
		t.Fatal(err)
	}
	if count() != before {
		t.Errorf("the server's own moves were recorded: %s", said(f.history(t, f.u, task)))
	}
	// Snoozing is the person's.
	if err := f.s.SnoozeReminder(ctx, f.u.ID, rem, time.Date(2031, 5, 6, 13, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if count() != before+1 {
		t.Errorf("snooze: %d, want %d", count(), before+1)
	}
}

func TestMovingATaskSaysNothingAboutItsReminders(t *testing.T) {
	f := newFx(t)
	task := f.add(t, "Cake", nil)
	at := "2031-05-04T09:00:00Z"
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeReminder, merge.ReminderID(f.u.ID, task), "task_id", task, "remind_at", at)))
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))

	// As the app does it: the copy and its reminder, then the originals deleted.
	pause()
	moved := newID()
	c := f.d.task(moved, other, "Cake", "V", nil)
	c.Fields["moved_from"] = merge.FieldState{Value: jv(task), Stamp: f.d.clock.Now()}
	newRem := merge.ReminderID(f.u.ID, moved)
	mustOK(t, push(t, f.s, f.u, c, f.d.change(merge.TypeReminder, newRem, "task_id", moved, "remind_at", at),
		f.d.change(merge.TypeTask, task, "deleted", true), f.d.change(merge.TypeReminder, merge.ReminderID(f.u.ID, task), "deleted", true)))
	wantSaid(t, reminderSaid(f.history(t, f.u, moved)), "reminder null>"+remindState(at))

	// A reminder added to the moved task afterwards is news.
	pause()
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeReminder, newID(), "task_id", moved, "remind_at", "2031-05-09T09:00:00Z")))
	if got := reminderSaid(f.history(t, f.u, moved)); len(got) != 2 {
		t.Errorf("added after the move: %s", said(got))
	}

	// Undoing a move brings the original and its reminder back without a word.
	pause()
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, moved, "deleted", true), f.d.change(merge.TypeReminder, newRem, "deleted", true),
		f.d.change(merge.TypeTask, task, "deleted", false), f.d.change(merge.TypeReminder, merge.ReminderID(f.u.ID, task), "deleted", false)))
	wantSaid(t, reminderSaid(f.history(t, f.u, task)), "reminder null>"+remindState(at))
}

// child adds a task under another.
func (f *fx) child(t *testing.T, list, parent, title string) string {
	t.Helper()
	pause()
	id := newID()
	mustOK(t, push(t, f.s, f.u, f.d.task(id, list, title, "V", parent)))
	return id
}

func TestATasksHistoryTellsWhatHappenedUnderIt(t *testing.T) {
	f := newFx(t)
	cake := f.add(t, "Cake", nil)
	icing := f.child(t, f.list, cake, "Icing")
	sugar := f.child(t, f.list, icing, "Sugar") // at any depth
	pause()
	f.edit(t, f.u, f.d, sugar, "completed", true)
	pause()
	f.edit(t, f.u, f.d, sugar, "completed", false)
	// Only that it came, went or was ticked: not what else changed about it, nor its reminders.
	pause()
	f.edit(t, f.u, f.d, icing, "title", "Frosting", "important", true)
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeReminder, newID(), "task_id", icing, "remind_at", "2031-05-04T09:00:00Z")))
	pause()
	f.edit(t, f.u, f.d, icing, "deleted", true, "trashed", true)
	got := f.history(t, f.u, cake)
	wantSaid(t, got,
		`deleted(Frosting) false>true`,
		`completed(Sugar) true>false`,
		`completed(Sugar) false>true`,
		`created(Sugar) >"Sugar"`,
		`created(Frosting) >"Icing"`,
		`created >"Cake"`)
	// Its own history stays its own, with what is under it.
	if got := f.history(t, f.u, sugar); len(got) != 3 || got[0].Sub != "" {
		t.Errorf("the subtask's own: %s", said(got))
	}
}

func TestARepeatingTaskReadyingItsSubtasksIsNotListed(t *testing.T) {
	f := newFx(t)
	bins := f.add(t, "Bins", nil, "due_date", "2031-05-05", "repeat", "weekly")
	glass := f.child(t, f.list, bins, "Glass")
	lids := f.child(t, f.list, glass, "Lids")
	pause()
	f.edit(t, f.u, f.d, lids, "completed", true)
	pause()
	mustOK(t, push(t, f.s, f.u,
		f.d.change(merge.TypeTask, bins, "due_date", "2031-05-12", "last_done", "2031-05-05"),
		f.d.change(merge.TypeTask, lids, "completed", false)))
	wantSaid(t, f.history(t, f.u, bins),
		`ticked "2031-05-05">"2031-05-12"`,
		`completed(Lids) false>true`,
		`created(Lids) >"Lids"`, `created(Glass) >"Glass"`, `created >"Bins"`)
	// Unticking one by hand later is listed.
	pause()
	f.edit(t, f.u, f.d, lids, "completed", true)
	later := time.Now().Add(time.Minute)
	f.s.now = func() time.Time { return later }
	mustOK(t, push(t, f.s, f.u, merge.Change{Type: merge.TypeTask, ID: lids, Fields: map[string]merge.FieldState{
		"completed": {Value: jv(false), Stamp: hlc.Stamp(fmt.Sprintf("%013x-0000-phone", later.UnixMilli()))}}}))
	if got := f.history(t, f.u, bins); got[0].Field != "completed" || got[0].Sub != "Lids" || compact(got[0].New) != "false" {
		t.Errorf("unticked by hand: %s", said(got))
	}
}

func TestAMovedTaskBringsWhatHappenedUnderItAlong(t *testing.T) {
	f := newFx(t)
	cake := f.add(t, "Cake", nil)
	icing := f.child(t, f.list, cake, "Icing")
	eggs := f.child(t, f.list, cake, "Eggs")
	pause()
	f.edit(t, f.u, f.d, icing, "completed", true)
	pause()
	f.edit(t, f.u, f.d, eggs, "deleted", true, "trashed", true)
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))

	// As the app does it: copies of the whole branch, then the originals deleted.
	pause()
	cake2, icing2 := newID(), newID()
	c := f.d.task(cake2, other, "Cake", "V", nil)
	c.Fields["moved_from"] = merge.FieldState{Value: jv(cake), Stamp: f.d.clock.Now()}
	s := f.d.task(icing2, other, "Icing", "V", cake2)
	s.Fields["moved_from"] = merge.FieldState{Value: jv(icing), Stamp: f.d.clock.Now()}
	mustOK(t, push(t, f.s, f.u, c, s))
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, cake, "deleted", true), f.d.change(merge.TypeTask, icing, "deleted", true)))

	wantSaid(t, f.history(t, f.u, cake2),
		"moved > @"+f.list+">"+other,
		`deleted(Eggs) false>true`,
		`completed(Icing) false>true`,
		`created(Eggs) >"Eggs"`, `created(Icing) >"Icing"`, `created >"Cake"`)
}

func TestMovingSomethingOutFromUnderATaskOrIntoItIsItsHistory(t *testing.T) {
	f := newFx(t)
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))
	cake := f.add(t, "Cake", nil)
	party := f.add(t, "Party", nil)
	icing := f.child(t, f.list, cake, "Cake") // moveTo names every copy "Cake"

	out := f.moveTo(t, f.u, icing, other, nil) // to another list
	wantSaid(t, f.history(t, f.u, cake)[:1], "moved_out(Cake) > @"+f.list+"/Cake>"+other)
	wantSaid(t, f.history(t, f.u, out)[:1], "moved > @"+f.list+"/Cake>"+other)

	in := f.moveTo(t, f.u, party, f.list, cake) // under this one
	wantSaid(t, f.history(t, f.u, cake)[:1], "moved(Cake) > @"+f.list+">"+f.list+"/Cake")
	frosting := f.child(t, f.list, cake, "Frosting")
	deeper := f.moveTo(t, f.u, in, f.list, frosting) // from one place under it to another
	wantSaid(t, f.history(t, f.u, cake)[:1], "moved(Cake) > @"+f.list+"/Cake>"+f.list+"/Frosting")
	in = deeper
	f.moveTo(t, f.u, in, f.list, nil) // and out again
	wantSaid(t, f.history(t, f.u, cake)[:1], "moved_out(Cake) > @"+f.list+"/Frosting>"+f.list)

	// Someone who cannot see where it went is told only that it went.
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, f.list, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	for _, e := range f.history(t, kim, cake) {
		if e.To != nil && e.To.List == other {
			t.Errorf("told of a list they cannot see: %s", said([]HistoryEntry{e}))
		}
	}
}

func TestATickFromANotificationDoesNotListItsSubtasksAsReopened(t *testing.T) {
	f := newFx(t)
	bins := f.add(t, "Bins", nil, "due_date", "2031-05-05", "repeat", "weekly")
	glass := f.child(t, f.list, bins, "Glass")
	pause()
	f.edit(t, f.u, f.d, glass, "completed", true)
	// The subtask was the only one, so the parent moved on in the app; here it is the notification's Done button.
	later := time.Now().Add(time.Minute)
	f.s.now = func() time.Time { return later }
	if err := f.s.CompleteTask(ctx, f.u.ID, f.list, bins); err != nil {
		t.Fatal(err)
	}
	got := f.history(t, f.u, bins)
	if got[0].Field != "ticked" {
		t.Errorf("newest: %s", said(got))
	}
	for _, e := range got {
		if e.Field == "completed" && compact(e.New) == "false" {
			t.Errorf("listed as reopened: %s", said(got))
		}
	}
}

func TestPagesCountOnlyWhatIsShown(t *testing.T) {
	f := newFx(t)
	cake := f.add(t, "Cake", nil)
	icing := f.child(t, f.list, cake, "Icing")
	// Renaming a subtask is not part of the parent's history, so these take no room on its pages.
	for i := 0; i < HistoryPage; i++ {
		f.edit(t, f.u, f.d, icing, "important", i%2 == 0)
		f.edit(t, f.u, f.d, cake, "important", i%2 == 0)
	}
	pause()
	f.edit(t, f.u, f.d, icing, "completed", true)
	first, err := f.s.History(ctx, f.u.ID, cake, "")
	if err != nil || len(first.Entries) != HistoryPage || first.Next == "" {
		t.Fatalf("first page: %d %q %v", len(first.Entries), first.Next, err)
	}
	rest, err := f.s.History(ctx, f.u.ID, cake, first.Next)
	if err != nil || len(rest.Entries) != 3 || rest.Next != "" {
		t.Fatalf("second page: %s %q %v", said(rest.Entries), rest.Next, err)
	}
	if first.Entries[0].Sub != "Icing" || rest.Entries[1].Sub != "Icing" || rest.Entries[2].Field != "created" {
		t.Errorf("ends: %s / %s", said(first.Entries[:1]), said(rest.Entries))
	}
	// Exactly a page has no "older".
	party := f.add(t, "Party", nil)
	for i := 0; i < HistoryPage-1; i++ {
		f.edit(t, f.u, f.d, party, "important", i%2 == 0)
	}
	if h, _ := f.s.History(ctx, f.u.ID, party, ""); len(h.Entries) != HistoryPage || h.Next != "" {
		t.Errorf("exactly a page: %d %q", len(h.Entries), h.Next)
	}
}

func TestWhatIsUnderATaskDoesNotGiveAwayAnotherList(t *testing.T) {
	f := newFx(t)
	private, shared := newID(), newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(private, "Private"), f.d.list(shared, "Shared")))
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, shared, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	cake := newID()
	mustOK(t, push(t, f.s, f.u, f.d.task(cake, shared, "Cake", "V", nil)))
	// Brought in from a list Kim cannot see, and another sent to it.
	present := newID()
	mustOK(t, push(t, f.s, f.u, f.d.task(present, private, "Present", "V", nil)))
	f.moveTo(t, f.u, present, shared, cake)
	card := f.child(t, shared, cake, "Card")
	f.moveTo(t, f.u, card, private, nil)

	got := f.history(t, kim, cake)
	wantSaid(t, got[:3],
		"moved_out(Card) > @"+shared+"/Cake>?",
		`created(Card) >"Card"`,
		"moved(Cake) > @?>"+shared+"/Cake")
	mine := f.history(t, f.u, cake)
	wantSaid(t, mine[:3],
		"moved_out(Card) > @"+shared+"/Cake>"+private,
		`created(Card) >"Card"`,
		"moved(Cake) > @"+private+">"+shared+"/Cake")

	// And what was under a task before it moved is not told to someone who joined it afterwards, on the new list only.
	trip := newID()
	mustOK(t, push(t, f.s, f.u, f.d.task(trip, private, "Trip", "V", nil)))
	secret := f.child(t, private, trip, "Surprise")
	pause()
	f.edit(t, f.u, f.d, secret, "deleted", true, "trashed", true)
	trip2 := f.moveTo(t, f.u, trip, shared, nil)
	wantSaid(t, f.history(t, kim, trip2), "moved > @?>"+shared)
	if got := f.history(t, f.u, trip2); len(got) != 4 || got[1].Sub != "Surprise" {
		t.Errorf("the owner: %s", said(got))
	}
}

func TestUndoingAMoveOutFromUnderATask(t *testing.T) {
	f := newFx(t)
	other := newID()
	mustOK(t, push(t, f.s, f.u, f.d.list(other, "Other")))
	cake := f.add(t, "Cake", nil)
	icing := f.child(t, f.list, cake, "Icing")
	gone := f.moveTo(t, f.u, icing, other, nil)
	pause()
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, gone, "deleted", true), f.d.change(merge.TypeTask, icing, "deleted", false)))
	wantSaid(t, f.history(t, f.u, cake)[:2], "deleted(Icing) true>false", "moved_out(Icing) > @"+f.list+"/Cake>"+other)
}

func TestASubtaskEmptiedFromTheTrashLeavesNoTraceAbove(t *testing.T) {
	f := newFx(t)
	cake := f.add(t, "Cake", nil)
	icing := f.child(t, f.list, cake, "Icing")
	pause()
	f.edit(t, f.u, f.d, icing, "deleted", true, "trashed", true)
	inDays(f, 31)
	if _, err := f.s.PurgeTrash(ctx); err != nil {
		t.Fatal(err)
	}
	wantSaid(t, f.history(t, f.u, cake), `created >"Cake"`)
}
