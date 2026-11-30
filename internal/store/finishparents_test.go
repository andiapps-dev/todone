package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

// The migration that finishes tasks whose subtasks are all done (011_finish_parents.sql). It runs once at start-up on
// real data, so it is exercised here on data built the way the app builds it, then run by hand (it is idempotent).

func runFinishParents(t *testing.T, s *Store) {
	t.Helper()
	body, err := migrationsFS.ReadFile("migrations/011_finish_parents.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, string(body)); err != nil {
		t.Fatalf("migration: %v", err)
	}
}

type fx struct {
	s    *Store
	u    User
	d    *dev
	list string
	n    int
}

func newFx(t *testing.T) *fx {
	s := requireDB(t)
	// Some tests move the store's clock; the next must not start in their future.
	s.now = time.Now
	u := mkUser(t, s, "sam")
	f := &fx{s: s, u: u, d: newDev(t, "dev1"), list: newID()}
	push(t, s, u, f.d.list(f.list, "L"))
	return f
}

// add pushes a task; extra holds more fields (completed, deleted, repeat).
func (f *fx) add(t *testing.T, title string, parent any, extra ...any) string {
	t.Helper()
	f.n++
	id := newID()
	pos := string(rune('A'+f.n)) + "V"
	c := f.d.task(id, f.list, title, pos, parent)
	for i := 0; i < len(extra); i += 2 {
		c.Fields[extra[i].(string)] = merge.FieldState{Value: jv(extra[i+1]), Stamp: f.d.clock.Now()}
	}
	mustOK(t, push(t, f.s, f.u, c))
	return id
}

type row struct {
	done    bool
	by      string
	stamp   string
	rev     int64
	hasBase bool
}

func (f *fx) rows(t *testing.T) (map[string]row, int64) {
	t.Helper()
	r := pull(t, f.s, f.u, nil)
	out := map[string]row{}
	for _, e := range r.Entities {
		if e.Type != merge.TypeTask {
			continue
		}
		var done bool
		if c, ok := e.Fields["completed"]; ok {
			_ = json.Unmarshal(c.Value, &done)
		}
		c := e.Fields["completed"]
		out[e.ID] = row{done: done, by: c.By, stamp: string(c.Stamp), rev: e.Rev, hasBase: c.Base != ""}
	}
	var version int64
	for _, l := range r.Lists {
		if l.ID == f.list {
			version = l.Version
		}
	}
	return out, version
}

func TestFinishParentsFinishesAParentWhoseSubtasksAreAllDone(t *testing.T) {
	f := newFx(t)
	p := f.add(t, "Party", nil)
	f.add(t, "Cake", p, "completed", true)
	f.add(t, "Balloons", p, "completed", true)
	_, v0 := f.rows(t)

	runFinishParents(t, f.s)
	got, v1 := f.rows(t)
	if !got[p].done {
		t.Fatal("the parent was not finished")
	}
	if got[p].by != "" || got[p].hasBase {
		t.Fatalf("the repair must carry no author (so nobody is told someone finished it): %+v", got[p])
	}
	if !strings.HasSuffix(got[p].stamp, "-0000-srv") || len(got[p].stamp) != len("0000000000000-0000-srv") {
		t.Fatalf("not a server stamp: %q", got[p].stamp)
	}
	if v1 != v0+1 || got[p].rev != v1 {
		t.Fatalf("devices could not pull it: list version %d -> %d, row rev %d", v0, v1, got[p].rev)
	}
	// A device that already held the list at the old version gets exactly that row.
	pr := pull(t, f.s, f.u, map[string]int64{f.list: v0})
	if len(pr.Entities) != 1 || pr.Entities[0].ID != p {
		t.Fatalf("pull since the old version: %+v", pr.Entities)
	}
}

func TestFinishParentsWorksUpThroughTheLevels(t *testing.T) {
	f := newFx(t)
	gp := f.add(t, "Grandparent", nil)
	p := f.add(t, "Parent", gp)
	f.add(t, "Leaf", p, "completed", true)
	runFinishParents(t, f.s)
	got, _ := f.rows(t)
	if !got[p].done || !got[gp].done {
		t.Fatalf("parent %v grandparent %v: both should be finished", got[p].done, got[gp].done)
	}
}

func TestFinishParentsLeavesAlone(t *testing.T) {
	f := newFx(t)
	open := f.add(t, "Has an open subtask", nil)
	f.add(t, "done", open, "completed", true)
	f.add(t, "still to do", open)

	deletedOpen := f.add(t, "Open subtask deleted", nil) // only a deleted one is open: the live ones are all done
	f.add(t, "done too", deletedOpen, "completed", true)
	f.add(t, "gone", deletedOpen, "deleted", true)

	onlyDeleted := f.add(t, "Only deleted subtasks", nil)
	f.add(t, "gone", onlyDeleted, "deleted", true, "completed", true)

	repeating := f.add(t, "Repeating", nil, "repeat", "weekly")
	f.add(t, "done", repeating, "completed", true)

	already := f.add(t, "Already done", nil, "completed", true)
	f.add(t, "done", already, "completed", true)

	deleted := f.add(t, "Deleted parent", nil, "deleted", true)
	f.add(t, "done", deleted, "completed", true)

	plain := f.add(t, "No subtasks", nil)

	before, _ := f.rows(t)
	runFinishParents(t, f.s)
	got, _ := f.rows(t)

	for name, id := range map[string]string{"an open subtask": open, "only deleted subtasks": onlyDeleted, "a repeating task": repeating, "a deleted parent": deleted, "no subtasks": plain} {
		if got[id].done {
			t.Errorf("%s: was finished", name)
		}
	}
	if !got[deletedOpen].done {
		t.Error("a task whose only open subtask is deleted should be finished: deleted tasks do not count")
	}
	if got[already] != before[already] {
		t.Errorf("an already finished task was touched: %+v -> %+v", before[already], got[already])
	}
}

func TestFinishParentsDoesNotTouchAListThatNeedsNothing(t *testing.T) {
	f := newFx(t)
	p := f.add(t, "Parent", nil)
	f.add(t, "open", p)
	_, v0 := f.rows(t)
	runFinishParents(t, f.s)
	_, v1 := f.rows(t)
	if v1 != v0 {
		t.Fatalf("the list version moved (%d -> %d) with nothing to repair", v0, v1)
	}
}

func TestFinishParentsIsSafeToRunAgain(t *testing.T) {
	f := newFx(t)
	p := f.add(t, "Party", nil)
	f.add(t, "Cake", p, "completed", true)
	runFinishParents(t, f.s)
	first, v1 := f.rows(t)
	runFinishParents(t, f.s)
	second, v2 := f.rows(t)
	if v1 != v2 || first[p] != second[p] {
		t.Fatalf("a second run changed things: version %d -> %d, %+v -> %+v", v1, v2, first[p], second[p])
	}
}

func TestFinishParentsOnlyTouchesTheListsThatNeedIt(t *testing.T) {
	f := newFx(t)
	p := f.add(t, "Party", nil)
	f.add(t, "Cake", p, "completed", true)
	other := newID()
	push(t, f.s, f.u, f.d.list(other, "Other"))
	push(t, f.s, f.u, f.d.task(newID(), other, "Plain", "5V", nil))
	var before int64
	if err := f.s.db.QueryRowContext(ctx, `SELECT version FROM lists WHERE id=$1`, other).Scan(&before); err != nil {
		t.Fatal(err)
	}
	runFinishParents(t, f.s)
	var after int64
	if err := f.s.db.QueryRowContext(ctx, `SELECT version FROM lists WHERE id=$1`, other).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("an unrelated list's version moved: %d -> %d", before, after)
	}
}

func TestAClientEditNewerThanTheRepairStillWins(t *testing.T) {
	// The repair is an ordinary server-stamped value: a later edit from a device (someone reopening the parent) beats it.
	f := newFx(t)
	p := f.add(t, "Party", nil)
	f.add(t, "Cake", p, "completed", true)
	runFinishParents(t, f.s)
	reopen := f.d.change(merge.TypeTask, p, "completed", false)
	mustOK(t, push(t, f.s, f.u, reopen))
	got, _ := f.rows(t)
	if got[p].done {
		t.Fatal("a later edit by a person lost to the repair")
	}
}
