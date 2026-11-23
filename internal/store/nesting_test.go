package store

import (
	"fmt"
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

// chain makes a list holding one task per level down to the limit and returns the list id and the ids,
// shallowest first.
func chain(t *testing.T, s *Store, u User, d *dev) (string, []string) {
	t.Helper()
	list := newID()
	mustOK(t, push(t, s, u, d.list(list, "L")))
	var ids []string
	var parent any
	for depth := 1; depth <= merge.MaxTaskDepth; depth++ {
		id := newID()
		mustOK(t, push(t, s, u, d.task(id, list, "level", "V", parent)))
		ids = append(ids, id)
		parent = id
	}
	return list, ids
}

func TestAuditCountsDepthsAndFindsNothingWrongInCleanData(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "ada")
	d := newDev(t, "d1")
	_, ids := chain(t, s, u, d)
	a, err := s.AuditStructure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.Tasks != len(ids) || a.MaxDepth != merge.MaxTaskDepth || a.Anomalies() != 0 {
		t.Fatalf("%+v", a)
	}
	for depth := 1; depth <= merge.MaxTaskDepth; depth++ {
		if a.ByDepth[depth] != 1 {
			t.Errorf("depth %d: %d tasks, want 1 (%v)", depth, a.ByDepth[depth], a.ByDepth)
		}
	}
	if want := fmt.Sprintf("%d tasks, deepest %d", merge.MaxTaskDepth, merge.MaxTaskDepth); !strings.Contains(a.String(), want) {
		t.Errorf("summary: %s", a)
	}
}

func TestAuditReportsEachKindOfBadStructure(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "bob")
	d := newDev(t, "d1")
	list, ids := chain(t, s, u, d)
	other, otherTask := newID(), newID()
	mustOK(t, push(t, s, u, d.list(other, "Other"), d.task(otherTask, other, "elsewhere", "V", nil)))

	setParent := func(id, parent string) {
		t.Helper()
		if _, err := s.db.Exec(`UPDATE entities SET fields = jsonb_set(fields, '{parent_id,value}', to_jsonb($2::text)) WHERE id=$1`, id, parent); err != nil {
			t.Fatal(err)
		}
	}
	// A task that names a parent that does not exist, one whose parent is in another list, and a loop.
	orphan, cross, a1, a2 := newID(), newID(), newID(), newID()
	mustOK(t, push(t, s, u,
		d.task(orphan, list, "orphan", "X", nil), d.task(cross, list, "cross", "Y", nil),
		d.task(a1, list, "a1", "Z", nil), d.task(a2, list, "a2", "Z", a1)))
	setParent(orphan, newID())
	setParent(cross, otherTask)
	setParent(a1, a2) // a1 -> a2 -> a1
	// And one hung too deep by writing around the rules: under the deepest task of the chain.
	deep := newID()
	mustOK(t, push(t, s, u, d.task(deep, list, "deep", "W", nil)))
	setParent(deep, ids[len(ids)-1])

	a, err := s.AuditStructure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.MissingParent != 1 || a.CrossListChild != 1 || a.InCycle != 2 || a.TooDeep != 1 {
		t.Fatalf("%+v", a)
	}
	if a.Anomalies() != 5 {
		t.Errorf("anomalies = %d, want 5", a.Anomalies())
	}
}

func TestAuditCountsTasksHiddenByADeletedAncestorButDoesNotCallThemProblems(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "cy")
	d := newDev(t, "d1")
	_, ids := chain(t, s, u, d)
	mustOK(t, push(t, s, u, d.change(merge.TypeTask, ids[1], "deleted", true)))
	a, err := s.AuditStructure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a.HiddenByDeletedAncestor != merge.MaxTaskDepth-2 || a.Anomalies() != 0 { // every level below 2 hangs under the deleted level 2
		t.Fatalf("%+v", a)
	}
}

func TestExportLeavesOutWhatHangsUnderADeletedTask(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "di")
	d := newDev(t, "d1")
	list, ids := chain(t, s, u, d)
	mustOK(t, push(t, s, u, d.change(merge.TypeTask, ids[1], "deleted", true)))
	out, err := s.ExportAll(ctx, u.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	var tasks []map[string]any
	for _, l := range out.Lists {
		if l.ID == list {
			tasks = l.Tasks
		}
	}
	if len(tasks) != 1 || tasks[0]["id"] != ids[0] {
		t.Fatalf("the export holds %d tasks, want only the one above the deleted task: %v", len(tasks), tasks)
	}
	// Restoring the middle one brings everything beneath it back.
	mustOK(t, push(t, s, u, d.change(merge.TypeTask, ids[1], "deleted", false)))
	out, _ = s.ExportAll(ctx, u.ID, "test")
	for _, l := range out.Lists {
		if l.ID == list && len(l.Tasks) != merge.MaxTaskDepth {
			t.Fatalf("after restoring: %d tasks, want %d", len(l.Tasks), merge.MaxTaskDepth)
		}
	}
}
