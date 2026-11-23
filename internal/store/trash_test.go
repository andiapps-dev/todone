package store

import (
	"encoding/json"
	"sort"
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

// Things a person deleted stay in the Trash for TrashDays and are then emptied (PurgeTrash).

type stub struct {
	has     map[string]bool
	deleted bool
	rev     int64
}

func (f *fx) stubs(t *testing.T) map[string]stub {
	t.Helper()
	out := map[string]stub{}
	r := pull(t, f.s, f.u, nil)
	for _, e := range r.Entities {
		st := stub{has: map[string]bool{}, rev: e.Rev}
		for k := range e.Fields {
			st.has[k] = true
		}
		_ = json.Unmarshal(e.Fields["deleted"].Value, &st.deleted)
		out[e.ID] = st
	}
	return out
}

func (f *fx) listVersion(t *testing.T) int64 {
	t.Helper()
	for _, l := range pull(t, f.s, f.u, nil).Lists {
		if l.ID == f.list {
			return l.Version
		}
	}
	t.Fatal("list not pulled")
	return 0
}

func inDays(f *fx, days int) {
	later := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	f.s.now = func() time.Time { return later }
}

func TestTrashIsEmptiedAfterThirtyDaysAndNotBefore(t *testing.T) {
	f := newFx(t)
	kept := f.add(t, "Kept", nil)
	trashed := f.add(t, "Trashed", nil, "deleted", true, "trashed", true)
	moved := f.add(t, "Moved away", nil, "deleted", true) // deleted but not by a person: never in the Trash, never emptied by it
	parent := f.add(t, "Party", nil, "deleted", true, "trashed", true)
	child := f.add(t, "Cake", parent, "deleted", true, "trashed", true)
	v0 := f.listVersion(t)

	inDays(f, 29)
	if n, err := f.s.PurgeTrash(ctx); err != nil || n != 0 {
		t.Fatalf("after 29 days: %d, %v", n, err)
	}
	if got := f.stubs(t); !got[trashed].has["title"] || f.listVersion(t) != v0 {
		t.Fatal("emptied too early")
	}

	inDays(f, 31)
	n, err := f.s.PurgeTrash(ctx)
	if err != nil || n != 3 {
		t.Fatalf("after 31 days: emptied %d, %v (want trashed, Party, Cake)", n, err)
	}
	got := f.stubs(t)
	for _, id := range []string{trashed, parent, child} {
		s := got[id]
		if s.has["title"] || s.has["description"] || !s.deleted || !s.has["trashed"] || !s.has["list_id"] {
			t.Errorf("%s is not a bare stub: %+v", id, s)
		}
		if s.rev != v0+1 {
			t.Errorf("%s rev %d, want %d so devices pull it", id, s.rev, v0+1)
		}
	}
	if !got[child].has["parent_id"] {
		t.Error("the stub of a subtask lost its parent")
	}
	if !got[kept].has["title"] || !got[moved].has["title"] {
		t.Error("something that was not in the Trash was emptied")
	}
	if f.listVersion(t) != v0+1 {
		t.Errorf("list version %d, want %d", f.listVersion(t), v0+1)
	}
	// Idempotent: nothing left to empty, and no needless version bumps.
	if n, err := f.s.PurgeTrash(ctx); err != nil || n != 0 {
		t.Fatalf("second run: %d, %v", n, err)
	}
	if f.listVersion(t) != v0+1 {
		t.Error("an empty run moved the list version")
	}
}

func TestEmptiedTaskStaysDeletedWhenAnOldPhoneEditsIt(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Old", nil, "deleted", true, "trashed", true)
	inDays(f, 31)
	if _, err := f.s.PurgeTrash(ctx); err != nil {
		t.Fatal(err)
	}
	phone := newDev(t, "phone")
	push(t, f.s, f.u, phone.change(merge.TypeTask, id, "completed", true))
	if got := f.stubs(t)[id]; !got.deleted || got.has["title"] {
		t.Fatalf("an old phone brought it back: %+v", got)
	}
}

func TestAListLeavingTheTrashTakesItsTasksAndRemindersAndConflicts(t *testing.T) {
	f := newFx(t)
	a := f.add(t, "Milk", nil)
	b := f.add(t, "Eggs", nil, "completed", true)
	rid := newID()
	push(t, f.s, f.u, f.d.change(merge.TypeReminder, rid, "task_id", a, "remind_at", "2030-01-01T09:00:00Z"))
	push(t, f.s, f.u, f.d.change(merge.TypeList, f.list, "deleted", true, "trashed", true))
	if _, err := f.s.db.ExecContext(ctx, `INSERT INTO conflicts(list_id, entity_type, entity_id, field, loser_user, loser_value, loser_stamp, winner_value, winner_stamp)
		VALUES($1,'task',$2,'title',$3,'"x"','a','"y"','b')`, f.list, a, f.u.ID); err != nil {
		t.Fatal(err)
	}

	inDays(f, 29)
	if n, _ := f.s.PurgeTrash(ctx); n != 0 {
		t.Fatalf("the list went early: %d", n)
	}
	inDays(f, 31)
	n, err := f.s.PurgeTrash(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 { // the list and its two tasks (the reminder is not counted)
		t.Fatalf("emptied %d, want 3", n)
	}
	got := f.stubs(t)
	for _, id := range []string{a, b, rid} {
		if got[id].has["title"] || got[id].has["remind_at"] || !got[id].deleted {
			t.Errorf("%s still has content: %+v", id, got[id])
		}
	}
	if got[f.list].has["name"] {
		t.Error("the list kept its name")
	}
	var c int
	if err := f.s.db.QueryRowContext(ctx, `SELECT count(*) FROM conflicts WHERE entity_id=$1`, a).Scan(&c); err != nil || c != 0 {
		t.Errorf("a conflict quoting the old content survived: %d %v", c, err)
	}
	ids := []string{}
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) != 4 {
		t.Errorf("rows were removed rather than emptied: %v", ids)
	}
}

func TestTrashedIsAFieldClientsMayWrite(t *testing.T) {
	f := newFx(t)
	id := f.add(t, "Task", nil)
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, id, "deleted", true, "trashed", true)))
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeTask, id, "deleted", false, "trashed", false)))
	mustOK(t, push(t, f.s, f.u, f.d.change(merge.TypeList, f.list, "trashed", true)))
}
