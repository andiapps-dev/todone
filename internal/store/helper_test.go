package store

import (
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

// The Helper role: someone on a list who acts on the tasks that are already there (ticks them off, assigns them,
// sets dates and notes) but cannot add, delete, rename, move or reorder them. These tests drive the real push path as
// each role and check, change by change, what is accepted and what is refused.

type opWorld struct {
	s                                 *Store
	owner, editor, helper, viewer     User
	stranger                          User
	dOwner, dEditor, dOp, dViewer     *dev
	list, task, sub, repeating, other string // other: a task in a list the helper is NOT on
	otherList                         string
}

// opSetup makes a list with one person in each role and a few tasks: a task with a subtask, and a repeating one.
func opSetup(t *testing.T) *opWorld {
	t.Helper()
	s := requireDB(t)
	w := &opWorld{s: s}
	w.owner, w.editor, w.helper = mkUser(t, s, "olga"), mkUser(t, s, "ed"), mkUser(t, s, "oscar")
	w.viewer, w.stranger = mkUser(t, s, "vic"), mkUser(t, s, "sid")
	w.dOwner, w.dEditor, w.dOp, w.dViewer = newDev(t, "olga1"), newDev(t, "ed1"), newDev(t, "oscar1"), newDev(t, "vic1")
	w.list, w.task, w.sub, w.repeating = newID(), newID(), newID(), newID()
	mustOK(t, push(t, s, w.owner, w.dOwner.list(w.list, "Chores"),
		w.dOwner.task(w.task, w.list, "Dishes", "V", nil),
		w.dOwner.task(w.sub, w.list, "Pots", "V", w.task),
		w.dOwner.change(merge.TypeTask, w.repeating, "list_id", w.list, "parent_id", nil, "title", "Bins", "position", "W",
			"due_date", "2026-11-23", "repeat", "weekly", "repeat_every", 1, "repeat_days", []int{1}),
	))
	for u, role := range map[User]string{w.editor: "editor", w.helper: "helper", w.viewer: "viewer"} {
		if err := s.SetMember(ctx, w.owner.ID, w.list, u.ID, role); err != nil {
			t.Fatalf("share as %s: %v", role, err)
		}
	}
	// a list the helper is not on at all
	w.otherList, w.other = newID(), newID()
	mustOK(t, push(t, s, w.stranger, newDev(t, "sid1").list(w.otherList, "Not yours"), newDev(t, "sid1").task(w.other, w.otherList, "Secret", "V", nil)))
	return w
}

func refused(res []ChangeResult) string {
	if len(res) == 1 && !res[0].OK {
		return res[0].Error
	}
	return ""
}

func (w *opWorld) taskField(t *testing.T, id, field string) string {
	t.Helper()
	r := pull(t, w.s, w.owner, nil)
	for _, e := range r.Entities {
		if e.Type == merge.TypeTask && e.ID == id {
			return string(e.Fields[field].Value)
		}
	}
	return ""
}

func TestAnHelperCanDoEverythingOnTheTasksThatAreThere(t *testing.T) {
	w := opSetup(t)
	for name, c := range map[string]merge.Change{
		"tick":                   w.dOp.change(merge.TypeTask, w.task, "completed", true),
		"untick":                 w.dOp.change(merge.TypeTask, w.task, "completed", false),
		"tick a subtask":         w.dOp.change(merge.TypeTask, w.sub, "completed", true),
		"set a due date":         w.dOp.change(merge.TypeTask, w.task, "due_date", "2026-12-24"),
		"clear a due date":       w.dOp.change(merge.TypeTask, w.task, "due_date", nil),
		"edit the notes":         w.dOp.change(merge.TypeTask, w.task, "description", "Use the blue sponge"),
		"clear the notes":        w.dOp.change(merge.TypeTask, w.task, "description", ""),
		"give it to the owner":   w.dOp.change(merge.TypeTask, w.task, "assignee", w.owner.ID),
		"give it to an editor":   w.dOp.change(merge.TypeTask, w.task, "assignee", w.editor.ID),
		"give it to themselves":  w.dOp.change(merge.TypeTask, w.task, "assignee", w.helper.ID),
		"take the assignee off":  w.dOp.change(merge.TypeTask, w.task, "assignee", nil),
		"tick a repeating task":  w.dOp.change(merge.TypeTask, w.repeating, "due_date", "2026-11-30", "last_done", "2026-11-23"),
		"several allowed fields": w.dOp.change(merge.TypeTask, w.task, "completed", true, "due_date", "2026-12-01", "description", "x", "assignee", w.editor.ID),
	} {
		if msg := refused(push(t, w.s, w.helper, c)); msg != "" {
			t.Errorf("%s was refused: %s", name, msg)
		}
	}
}

func TestAnHelperCanBeGivenTasksButAViewerCannot(t *testing.T) {
	w := opSetup(t)
	// An editor assigns to each kind of person on the list.
	for name, c := range map[string]struct {
		who  string
		want string // "" = accepted
	}{
		"the owner":    {w.owner.ID, ""},
		"an editor":    {w.editor.ID, ""},
		"a helper":     {w.helper.ID, ""},
		"a viewer":     {w.viewer.ID, "cannot work on this list"},
		"a stranger":   {w.stranger.ID, "cannot work on this list"},
		"someone made": {newID(), "cannot work on this list"},
	} {
		msg := refused(push(t, w.s, w.editor, w.dEditor.change(merge.TypeTask, w.task, "assignee", c.who)))
		if (c.want == "") != (msg == "") || !strings.Contains(msg, c.want) {
			t.Errorf("assigning to %s: %q, want %q", name, msg, c.want)
		}
	}
	// And a helper may assign to the same people, no others.
	if msg := refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeTask, w.task, "assignee", w.viewer.ID))); !strings.Contains(msg, "cannot work") {
		t.Errorf("a helper gave a task to a viewer: %q", msg)
	}
}

func TestAnHelperCannotAddDeleteRenameMoveOrReorder(t *testing.T) {
	w := opSetup(t)
	other := newID()
	for name, c := range map[string]struct {
		change merge.Change
		want   string
	}{
		"add a task":                         {w.dOp.task(other, w.list, "New", "X", nil), "cannot add tasks"},
		"add a subtask":                      {w.dOp.task(other, w.list, "New", "X", w.task), "cannot add tasks"},
		"add one with no list":               {w.dOp.change(merge.TypeTask, other, "completed", true), "unknown entity"},
		"rename a task":                      {w.dOp.change(merge.TypeTask, w.task, "title", "Renamed"), "title"},
		"reorder":                            {w.dOp.change(merge.TypeTask, w.task, "position", "A"), "position"},
		"move under another task":            {w.dOp.change(merge.TypeTask, w.sub, "parent_id", w.repeating), "parent id"},
		"move to the top level":              {w.dOp.change(merge.TypeTask, w.sub, "parent_id", nil), "parent id"},
		"delete":                             {w.dOp.change(merge.TypeTask, w.task, "deleted", true), "deleted"},
		"send to the trash":                  {w.dOp.change(merge.TypeTask, w.task, "deleted", true, "trashed", true), "deleted"},
		"restore":                            {w.dOp.change(merge.TypeTask, w.task, "trashed", false), "trashed"},
		"star":                               {w.dOp.change(merge.TypeTask, w.task, "important", true), "important"},
		"add a link":                         {w.dOp.change(merge.TypeTask, w.task, "url", "https://example.com/"), "url"},
		"start a repeat":                     {w.dOp.change(merge.TypeTask, w.task, "repeat", "daily"), "repeat"},
		"change a repeat":                    {w.dOp.change(merge.TypeTask, w.repeating, "repeat_every", 2), "repeat every"},
		"change repeat days":                 {w.dOp.change(merge.TypeTask, w.repeating, "repeat_days", []int{2}), "repeat days"},
		"stop a repeat":                      {w.dOp.change(merge.TypeTask, w.repeating, "repeat", ""), "repeat"},
		"rename the list":                    {w.dOp.change(merge.TypeList, w.list, "name", "Mine"), "only the list owner"},
		"delete the list":                    {w.dOp.change(merge.TypeList, w.list, "deleted", true), "only the list owner"},
		"recolour the list":                  {w.dOp.change(merge.TypeList, w.list, "color", "red"), "only the list owner"},
		"move a task to a list it is not on": {w.dOp.change(merge.TypeTask, w.task, "list_id", w.otherList), "list not found"},
	} {
		msg := refused(push(t, w.s, w.helper, c.change))
		if msg == "" {
			t.Errorf("%s was accepted", name)
		} else if !strings.Contains(msg, c.want) {
			t.Errorf("%s: refused as %q, want it to mention %q", name, msg, c.want)
		}
	}
	// Nothing above got through.
	if got := titles(pull(t, w.s, w.owner, nil)); got[w.task] != "Dishes" || got[other] != "" || len(got) != 3 {
		t.Fatalf("the list changed: %v", got)
	}
	if w.taskField(t, w.task, "deleted") != "" || w.taskField(t, w.task, "important") != "" || w.taskField(t, w.task, "url") != "" {
		t.Fatal("a refused change was applied")
	}
}

func TestAChangeThatMixesAllowedAndForbiddenFieldsIsRefusedWholly(t *testing.T) {
	w := opSetup(t)
	c := w.dOp.change(merge.TypeTask, w.task, "completed", true, "title", "Sneaky")
	if msg := refused(push(t, w.s, w.helper, c)); !strings.Contains(msg, "title") {
		t.Fatalf("a mixed change got through or was refused for the wrong reason: %q", msg)
	}
	if w.taskField(t, w.task, "completed") == "true" {
		t.Fatal("the allowed half of a refused change was applied")
	}
	// Several changes in one push are judged one by one: the allowed one is applied, the forbidden one is not.
	res := push(t, w.s, w.helper,
		w.dOp.change(merge.TypeTask, w.task, "completed", true),
		w.dOp.change(merge.TypeTask, w.sub, "title", "Pans"),
	)
	if !res[0].OK || res[1].OK {
		t.Fatalf("results %+v: want the tick accepted and the rename refused", res)
	}
	if w.taskField(t, w.task, "completed") != "true" || w.taskField(t, w.sub, "title") != `"Pots"` {
		t.Fatal("the two changes did not land independently")
	}
}

func TestAnHelperStillHasTheirOwnRemindersAndListSettings(t *testing.T) {
	w := opSetup(t)
	rid := newID()
	mustOK(t, push(t, w.s, w.helper, w.dOp.change(merge.TypeReminder, rid, "task_id", w.task, "remind_at", "2026-12-01T09:00:00Z")))
	pid := merge.ListPrefID(w.helper.ID, w.list)
	mustOK(t, push(t, w.s, w.helper, w.dOp.change(merge.TypeListPref, pid, "list_id", w.list, "pinned", true)))
	// Personal means personal: the owner never receives them.
	for _, e := range pull(t, w.s, w.owner, nil).Entities {
		if e.Type == merge.TypeReminder || e.Type == merge.TypeListPref {
			if e.ID == rid || e.ID == pid {
				t.Fatalf("the helper's %s reached the owner", e.Type)
			}
		}
	}
	// And a reminder for a task in a list they are not on is still refused.
	if msg := refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeReminder, newID(), "task_id", w.other, "remind_at", "2026-12-01T09:00:00Z"))); msg == "" {
		t.Fatal("a reminder for a task on a list the helper is not on was accepted")
	}
}

func TestOtherRolesAreUnchangedByTheNewOne(t *testing.T) {
	w := opSetup(t)
	// A viewer still cannot do even what a helper can.
	for name, c := range map[string]merge.Change{
		"tick":   w.dViewer.change(merge.TypeTask, w.task, "completed", true),
		"assign": w.dViewer.change(merge.TypeTask, w.task, "assignee", w.owner.ID),
		"date":   w.dViewer.change(merge.TypeTask, w.task, "due_date", "2026-12-01"),
		"notes":  w.dViewer.change(merge.TypeTask, w.task, "description", "x"),
	} {
		if msg := refused(push(t, w.s, w.viewer, c)); !strings.Contains(msg, "read-only") {
			t.Errorf("a viewer's %s: %q", name, msg)
		}
	}
	// An editor still can do all of it, and add, rename and delete.
	other := newID()
	mustOK(t, push(t, w.s, w.editor,
		w.dEditor.change(merge.TypeTask, w.task, "completed", true, "title", "Dishes!", "important", true, "url", "https://example.com/"),
		w.dEditor.task(other, w.list, "Added", "Z", nil),
		w.dEditor.change(merge.TypeTask, w.sub, "deleted", true, "trashed", true),
	))
	// The owner too, including the list itself.
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeList, w.list, "name", "Chores 2")))
}

func TestAnHelperCannotReachIntoAnotherList(t *testing.T) {
	w := opSetup(t)
	// A task in a list they are not on, by name and by claiming their own list.
	if msg := refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeTask, w.other, "completed", true))); msg == "" {
		t.Fatal("ticked a task on a list they are not on")
	}
	c := w.dOp.change(merge.TypeTask, w.other, "completed", true)
	// pushing it claiming to be in their own list: the entity lives elsewhere, so it is refused
	res, err := w.s.Push(ctx, w.helper.ID, []merge.Change{c})
	if err != nil || res[0].OK {
		t.Fatalf("cross-list tick: %+v %v", res, err)
	}
	if w.taskField(t, w.other, "completed") == "true" {
		t.Fatal("the other list's task was ticked")
	}
}

func TestRolesCanBeChangedAndRemovedAndTheHelperFollows(t *testing.T) {
	w := opSetup(t)
	tick := func(done bool) string {
		return refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeTask, w.task, "completed", done)))
	}
	if msg := tick(true); msg != "" {
		t.Fatalf("helper tick: %s", msg)
	}
	// demoted to viewer: nothing at all
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.helper.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if msg := tick(false); !strings.Contains(msg, "read-only") {
		t.Fatalf("a demoted helper could still tick: %q", msg)
	}
	// promoted to editor: everything
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.helper.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if msg := refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeTask, w.task, "title", "Now an editor"))); msg != "" {
		t.Fatalf("a promoted helper could not rename: %s", msg)
	}
	// and back to helper: renaming stops again
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.helper.ID, "helper"); err != nil {
		t.Fatal(err)
	}
	if msg := refused(push(t, w.s, w.helper, w.dOp.change(merge.TypeTask, w.task, "title", "Again"))); !strings.Contains(msg, "title") {
		t.Fatalf("a helper again could rename: %q", msg)
	}
	// removed: not even a hint that the list exists
	if err := w.s.RemoveMember(ctx, w.owner.ID, w.list, w.helper.ID); err != nil {
		t.Fatal(err)
	}
	if msg := tick(true); !strings.Contains(msg, "list not found") {
		t.Fatalf("a removed helper: %q", msg)
	}
}

func TestOnlyTheOwnerCanMakeSomeoneAnHelper(t *testing.T) {
	w := opSetup(t)
	for name, who := range map[string]User{"an editor": w.editor, "a helper": w.helper, "a viewer": w.viewer, "a stranger": w.stranger} {
		if err := w.s.SetMember(ctx, who.ID, w.list, w.stranger.ID, "helper"); err != ErrForbidden && err != ErrNotFound {
			t.Errorf("%s made someone a helper: %v", name, err)
		}
	}
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.stranger.ID, "helper"); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.stranger.ID, "admin"); err == nil || !strings.Contains(err.Error(), "helper") {
		t.Fatalf("an unknown role: %v", err)
	}
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.owner.ID, "helper"); err == nil {
		t.Fatal("the owner was made a helper of their own list")
	}
}

func TestTheHelperSeesTheListWithTheirRoleAndTheRoleShowsInPeople(t *testing.T) {
	w := opSetup(t)
	r := pull(t, w.s, w.helper, nil)
	var found bool
	for _, l := range r.Lists {
		if l.ID == w.list {
			found = true
			if l.Role != "helper" {
				t.Errorf("the helper's own role reads %q", l.Role)
			}
		}
	}
	if !found {
		t.Fatal("the helper cannot see the list")
	}
	var seen string
	for _, l := range pull(t, w.s, w.owner, nil).Lists {
		for _, m := range l.Members {
			if m.UserID == w.helper.ID {
				seen = m.Role
			}
		}
	}
	if seen != "helper" {
		t.Errorf("the owner sees the helper as %q", seen)
	}
	// Everything on the list is visible to a helper, as to the others (they act on it).
	if got := titles(r); got[w.task] != "Dishes" || got[w.sub] != "Pots" || got[w.repeating] != "Bins" {
		t.Errorf("the helper sees %v", got)
	}
	if _, leaked := titles(r)[w.other]; leaked {
		t.Fatal("the helper can see a list they are not on")
	}
}

func TestEveryTaskFieldIsDecidedForHelpers(t *testing.T) {
	// A task field added later must be put on one side or the other, deliberately.
	for name := range merge.Schemas[merge.TypeTask] {
		allowed, denied := merge.HelperTaskFields[name], merge.HelperDeniedTaskFields[name]
		if allowed == denied {
			t.Errorf("task field %q must be in exactly one of HelperTaskFields and HelperDeniedTaskFields (allowed=%v, denied=%v)", name, allowed, denied)
		}
	}
	for name := range merge.HelperTaskFields {
		if _, ok := merge.Schemas[merge.TypeTask][name]; !ok {
			t.Errorf("HelperTaskFields names %q, which is not a task field", name)
		}
	}
	for name := range merge.HelperDeniedTaskFields {
		if _, ok := merge.Schemas[merge.TypeTask][name]; !ok {
			t.Errorf("HelperDeniedTaskFields names %q, which is not a task field", name)
		}
	}
}

func TestHelperCannotSaveALinkIntoAList(t *testing.T) {
	w := opSetup(t)
	for name, c := range map[string]struct {
		who  User
		want bool
	}{"the owner": {w.owner, true}, "an editor": {w.editor, true}, "a helper": {w.helper, false}, "a viewer": {w.viewer, false}} {
		_, err := w.s.Capture(ctx, c.who.ID, CaptureReq{ListID: w.list, Title: "Read later", URL: "https://example.com/" + strings.ReplaceAll(name, " ", "-")})
		if c.want && err != nil {
			t.Errorf("%s could not save a link: %v", name, err)
		}
		if !c.want && err != ErrForbidden {
			t.Errorf("%s saved a link into the list (%v)", name, err)
		}
	}
}

// ---- the role was called "operator" on dev before it was ever released ----

func TestADatabaseThatHadTheEarlierNameComesOutRight(t *testing.T) {
	s := requireDB(t)
	owner, ollie, vic := mkUser(t, s, "olga"), mkUser(t, s, "ollie"), mkUser(t, s, "vic")
	d := newDev(t, "d1")
	list := newID()
	mustOK(t, push(t, s, owner, d.list(list, "Chores")))

	// Put the database back the way the earlier version left it: the old rule, and someone holding the old name.
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE list_members DROP CONSTRAINT list_members_role_check`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE list_members ADD CONSTRAINT list_members_role_check CHECK (role IN ('editor', 'operator', 'viewer'))`); err != nil {
		t.Fatal(err)
	}
	for u, role := range map[User]string{ollie: "operator", vic: "viewer"} {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO list_members(list_id, user_id, role) VALUES($1, $2, $3)`, list, u.ID, role); err != nil {
			t.Fatalf("setting up %s: %v", role, err)
		}
	}

	body, err := migrationsFS.ReadFile("migrations/012_helper_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ { // and it is safe to run again
		if _, err := s.db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("migration, run %d: %v", run, err)
		}
	}

	role := func(u User) string {
		got, err := s.MemberRole(ctx, list, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := role(ollie); got != "helper" {
		t.Errorf("someone who had the earlier name now has %q", got)
	}
	if got := role(vic); got != "viewer" {
		t.Errorf("someone else's role changed: %q", got)
	}
	// The earlier name is gone for good; the new one and the others are accepted.
	for name, want := range map[string]bool{"helper": true, "editor": true, "viewer": true, "operator": false, "admin": false} {
		err := s.SetMember(ctx, owner.ID, list, mkUser(t, s, "p"+name).ID, name)
		if (err == nil) != want {
			t.Errorf("SetMember as %q: err=%v, want accepted=%v", name, err, want)
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE list_members SET role='operator' WHERE user_id=$1`, ollie.ID); err == nil {
		t.Error("the database still accepts the earlier name")
	}
}
