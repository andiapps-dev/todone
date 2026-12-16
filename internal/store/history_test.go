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

// said is each entry as "field old>new", newest first.
func said(es []HistoryEntry) string {
	var out []string
	for _, e := range es {
		out = append(out, fmt.Sprintf("%s %s>%s", e.Field, compact(e.Old), compact(e.New)))
	}
	return strings.Join(out, "; ")
}

func wantSaid(t *testing.T, es []HistoryEntry, want ...string) {
	t.Helper()
	if got := said(es); got != strings.Join(want, "; ") {
		t.Errorf("history:\n got %s\nwant %s", got, strings.Join(want, "; "))
	}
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
		{[]any{"repeat", "weekly", "repeat_every", 2}, `repeat null>{"days":[],"every":2,"repeat":"weekly"}`},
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
	wantSaid(t, got, `moved "`+other+`">"Cake"`, `moved "`+f.list+`">"Cake"`, `important false>true`, `created >"Cake"`)

	// Someone on the list it is in now, but not the one it came from, is not told what happened there.
	kim := mkUser(t, f.s, "kim")
	if err := f.s.SetMember(ctx, f.u.ID, other, kim.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	wantSaid(t, f.history(t, kim, third), `moved "`+other+`">"Cake"`, `moved >"Cake"`)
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
