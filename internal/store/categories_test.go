package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/merge"
)

// Categories: a list's own set of named, coloured groups, which a task names by id. Everyone on the list sees them, but
// only an editor or the owner may change them (it is how the list is organised), and a list can only hold so many.

func (d *dev) category(id, listID, name, pos string) merge.Change {
	return d.change(merge.TypeCategory, id, "list_id", listID, "name", name, "color", "teal", "position", pos)
}

func TestAnEditorMakesCategoriesAndPutsTasksInThemAndEveryoneSeesThem(t *testing.T) {
	w := opSetup(t)
	cat := newID()
	mustOK(t, push(t, w.s, w.editor, w.dEditor.category(cat, w.list, "Errands", "V")))
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeTask, w.task, "category_id", cat)))
	for _, who := range []User{w.owner, w.helper, w.viewer} {
		var seenCat, seenTask bool
		for _, e := range pull(t, w.s, who, nil).Entities {
			if e.Type == merge.TypeCategory && e.ID == cat {
				seenCat = string(e.Fields["name"].Value) == `"Errands"`
			}
			if e.Type == merge.TypeTask && e.ID == w.task {
				seenTask = string(e.Fields["category_id"].Value) == `"`+cat+`"`
			}
		}
		if !seenCat || !seenTask {
			t.Errorf("%s does not see the category (%v) and the task in it (%v)", who.Username, seenCat, seenTask)
		}
	}
	// a task can be taken out again
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeTask, w.task, "category_id", nil)))
	if got := w.taskField(t, w.task, "category_id"); got != "null" {
		t.Errorf("category_id after clearing = %s", got)
	}
}

func TestOnlyEditorsAndTheOwnerChangeCategories(t *testing.T) {
	w := opSetup(t)
	cat := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.category(cat, w.list, "Errands", "V")))
	for name, tc := range map[string]struct {
		who User
		d   *dev
		c   merge.Change
	}{
		"a helper makes one":           {w.helper, w.dOp, w.dOp.category(newID(), w.list, "Mine", "W")},
		"a viewer makes one":           {w.viewer, w.dViewer, w.dViewer.category(newID(), w.list, "Mine", "W")},
		"a helper renames one":         {w.helper, w.dOp, w.dOp.change(merge.TypeCategory, cat, "name", "Renamed")},
		"a viewer deletes one":         {w.viewer, w.dViewer, w.dViewer.change(merge.TypeCategory, cat, "deleted", true)},
		"a helper files a task":        {w.helper, w.dOp, w.dOp.change(merge.TypeTask, w.task, "category_id", cat)},
		"a viewer files a task":        {w.viewer, w.dViewer, w.dViewer.change(merge.TypeTask, w.task, "category_id", cat)},
		"a stranger makes one":         {w.stranger, newDev(t, "sid2"), newDev(t, "sid2").category(newID(), w.list, "Mine", "W")},
		"one in someone's list":        {w.editor, w.dEditor, w.dEditor.category(newID(), w.otherList, "Mine", "W")},
		"a category moved lists":       {w.editor, w.dEditor, w.dEditor.change(merge.TypeCategory, cat, "list_id", w.otherList)},
		"a made-up colour":             {w.editor, w.dEditor, w.dEditor.change(merge.TypeCategory, cat, "color", "chartreuse")},
		"an empty name":                {w.editor, w.dEditor, w.dEditor.change(merge.TypeCategory, cat, "name", "")},
		"a name that is too long":      {w.editor, w.dEditor, w.dEditor.change(merge.TypeCategory, cat, "name", strings.Repeat("x", merge.MaxCategoryName+1))},
		"a category that is not an id": {w.editor, w.dEditor, w.dEditor.change(merge.TypeTask, w.task, "category_id", "errands")},
	} {
		if msg := refused(push(t, w.s, tc.who, tc.c)); msg == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	// what an editor may do still works
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeCategory, cat, "name", "Chores", "color", "rose")))
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeCategory, cat, "deleted", true)))
}

func TestAListHoldsAtMostThirtyLiveCategories(t *testing.T) {
	w := opSetup(t)
	ids := make([]string, 0, merge.MaxCategories)
	pos := ""
	for i := 0; i < merge.MaxCategories; i++ {
		id := newID()
		ids = append(ids, id)
		var err error
		if pos, err = fracindex.Between(pos, ""); err != nil {
			t.Fatal(err)
		}
		mustOK(t, push(t, w.s, w.owner, w.dOwner.category(id, w.list, fmt.Sprintf("Category %d", i), pos)))
	}
	if msg := refused(push(t, w.s, w.owner, w.dOwner.category(newID(), w.list, "One too many", "Z"))); !strings.Contains(msg, "at most 30") {
		t.Errorf("the 31st category: %q", msg)
	}
	// a deleted one no longer counts
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeCategory, ids[0], "deleted", true)))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.category(newID(), w.list, "Room again", "Z")))
	// the limit is per list
	mustOK(t, push(t, w.s, w.stranger, newDev(t, "sid3").category(newID(), w.otherList, "Elsewhere", "V")))
}

func TestTheExportListsCategoriesAndLeavesOutDeletedOnes(t *testing.T) {
	w := opSetup(t)
	keep, gone := newID(), newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.category(keep, w.list, "Errands", "V"), w.dOwner.category(gone, w.list, "Old", "W")))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.task, "category_id", keep), w.dOwner.change(merge.TypeCategory, gone, "deleted", true)))
	out, err := w.s.ExportAll(ctx, w.viewer.ID, "9.9.9") // a viewer gets the categories too, as they see them
	if err != nil {
		t.Fatal(err)
	}
	var l *ExportList
	for i := range out.Lists {
		if out.Lists[i].ID == w.list {
			l = &out.Lists[i]
		}
	}
	if l == nil || len(l.Categories) != 1 || l.Categories[0]["name"] != "Errands" || l.Categories[0]["id"] != keep {
		t.Fatalf("categories = %+v", l)
	}
	raw, _ := json.Marshal(l.Tasks)
	if !strings.Contains(string(raw), keep) {
		t.Error("the task does not name its category in the export")
	}
}

func TestACategoryLeavesWithItsListFromTheTrash(t *testing.T) {
	f := newFx(t)
	cat := newID()
	push(t, f.s, f.u, f.d.category(cat, f.list, "Errands", "V"))
	push(t, f.s, f.u, f.d.change(merge.TypeList, f.list, "deleted", true, "trashed", true))
	inDays(f, 31)
	if _, err := f.s.PurgeTrash(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.stubs(t)[cat]; got.has["name"] || !got.deleted {
		t.Errorf("the category kept its name after its list was emptied: %+v", got)
	}
}
