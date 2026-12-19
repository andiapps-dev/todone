package store

import (
	"fmt"
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

// The 1.20 tidy-up is done by the server for everyone at its first start: "Look at later" and "Needs review" lists
// are emptied into the Inbox as categories, so it does not depend on any device.

type foldWorld struct {
	s      *Store
	u      User
	d      *dev
	inbox  string
	later  string
	review string
}

func foldSetup(t *testing.T) *foldWorld {
	t.Helper()
	w := &foldWorld{s: requireDB(t), d: newDev(t, "fold1")}
	// the tests share a database, and an earlier one will have recorded the tidy-up as done
	if _, err := w.s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, FoldMarker); err != nil {
		t.Fatal(err)
	}
	w.u = mkUser(t, w.s, "fran")
	w.inbox, w.later, w.review = newID(), newID(), newID()
	return w
}

// entity returns the stored fields of one entity as the person sees them, or nil.
func (w *foldWorld) entities(t *testing.T) map[string]EntityOut {
	t.Helper()
	out := map[string]EntityOut{}
	for _, e := range pull(t, w.s, w.u, nil).Entities {
		out[e.Type+"/"+e.ID] = e
	}
	return out
}

func str(e EntityOut, field string) string { return strings.Trim(string(e.Fields[field].Value), `"`) }

// live returns the live tasks (not deleted) of a list, by title.
func (w *foldWorld) live(t *testing.T, list string) map[string]EntityOut {
	t.Helper()
	out := map[string]EntityOut{}
	for _, e := range w.entities(t) {
		if e.Type == merge.TypeTask && str(e, "list_id") == list && string(e.Fields["deleted"].Value) != "true" {
			out[str(e, "title")] = e
		}
	}
	return out
}

func (w *foldWorld) categoryNamed(t *testing.T, list, name string) (EntityOut, bool) {
	t.Helper()
	for _, e := range w.entities(t) {
		if e.Type == merge.TypeCategory && str(e, "list_id") == list && str(e, "name") == name && string(e.Fields["deleted"].Value) != "true" {
			return e, true
		}
	}
	return EntityOut{}, false
}

func TestFoldMovesTheListsIntoTheInboxAsCategories(t *testing.T) {
	w := foldSetup(t)
	a, a1, done, gone, b, keep := newID(), newID(), newID(), newID(), newID(), newID()
	rem := merge.ReminderID(w.u.ID, a)
	mustOK(t, push(t, w.s, w.u,
		w.d.list(w.inbox, "Inbox"), w.d.task(keep, w.inbox, "Already here", "V", nil),
		w.d.list(w.later, "Look at Later"),
		w.d.change(merge.TypeTask, a, "list_id", w.later, "parent_id", nil, "title", "Read this", "position", "V", "url", "https://example.com/x", "important", true, "due_date", "2027-01-05"),
		w.d.task(a1, w.later, "Page two", "V", a),
		w.d.change(merge.TypeTask, done, "list_id", w.later, "parent_id", nil, "title", "Finished one", "position", "W", "completed", true),
		w.d.task(gone, w.later, "Already deleted", "X", nil),
		w.d.change(merge.TypeReminder, rem, "task_id", a, "remind_at", "2030-01-01T10:00:00Z"),
		w.d.list(w.review, "needs review"), w.d.task(b, w.review, "Check the thing", "V", nil),
	))
	mustOK(t, push(t, w.s, w.u, w.d.change(merge.TypeTask, gone, "deleted", true)))
	if err := w.s.SaveShareSettings(ctx, w.u.ID, ShareSettings{ListID: w.later, Ask: true}); err != nil {
		t.Fatal(err)
	}

	rep, err := w.s.FoldIntoInbox(ctx)
	if err != nil || !rep.Done || rep.Tasks != 3 || rep.Lists != 2 || rep.Failed != 0 {
		t.Fatalf("FoldIntoInbox = %+v, %v; want 3 tasks and 2 lists moved", rep, err)
	}

	review, ok1 := w.categoryNamed(t, w.inbox, "To review")
	later, ok2 := w.categoryNamed(t, w.inbox, "Look at later")
	if !ok1 || !ok2 {
		t.Fatalf("the Inbox is missing its categories: To review %v, Look at later %v", ok1, ok2)
	}
	in := w.live(t, w.inbox)
	if len(in) != 5 {
		t.Fatalf("Inbox holds %d tasks, want 5 (1 there already, 3 moved, 1 subtask): %v", len(in), keys(in))
	}
	if got := str(in["Read this"], "category_id"); got != later.ID {
		t.Errorf("Read this is in category %s, want Look at later %s", got, later.ID)
	}
	if got := str(in["Finished one"], "category_id"); got != later.ID || string(in["Finished one"].Fields["completed"].Value) != "true" {
		t.Errorf("a finished task should keep its tick and category: %v", in["Finished one"].Fields)
	}
	if got := str(in["Check the thing"], "category_id"); got != review.ID {
		t.Errorf("Check the thing is in category %s, want To review %s", got, review.ID)
	}
	if got := str(in["Already here"], "category_id"); got != "" {
		t.Errorf("what was already in the Inbox gets no category, has %q", got)
	}
	if str(in["Page two"], "parent_id") != in["Read this"].ID || str(in["Page two"], "category_id") != "" {
		t.Errorf("the subtask should sit under the copy and have no category of its own: %v", in["Page two"].Fields)
	}
	r := in["Read this"]
	if str(r, "url") != "https://example.com/x" || string(r.Fields["important"].Value) != "true" || str(r, "due_date") != "2027-01-05" {
		t.Errorf("the copy lost fields: %v", r.Fields)
	}
	if _, ok := in["Already deleted"]; ok {
		t.Errorf("a task deleted before was brought back")
	}
	if len(w.live(t, w.later)) != 0 || len(w.live(t, w.review)) != 0 {
		t.Errorf("the old lists still have live tasks")
	}
	all := w.entities(t)
	for _, id := range []string{w.later, w.review} {
		l := all[merge.TypeList+"/"+id]
		if string(l.Fields["deleted"].Value) != "true" || string(l.Fields["trashed"].Value) != "true" {
			t.Errorf("list %s should be in the Trash: %v", id, l.Fields)
		}
	}
	// the reminder moved with the task
	oldRem := all[merge.TypeReminder+"/"+rem]
	if string(oldRem.Fields["deleted"].Value) != "true" {
		t.Errorf("the old reminder should be deleted: %v", oldRem.Fields)
	}
	found := false
	for _, e := range all {
		if e.Type == merge.TypeReminder && str(e, "task_id") == r.ID && str(e, "remind_at") == "2030-01-01T10:00:00Z" && string(e.Fields["deleted"].Value) != "true" {
			found = true
		}
	}
	if !found {
		t.Errorf("the reminder did not come along to the copy")
	}
	// where shared links go follows, and whether to ask is kept
	if ss, err := w.s.ShareSettings(ctx, w.u.ID); err != nil || ss.ListID != w.inbox || !ss.Ask {
		t.Errorf("share settings = %+v, %v; want the Inbox with ask kept", ss, err)
	}

	// it is recorded, so a second start does nothing
	if rep, err := w.s.FoldIntoInbox(ctx); err != nil || rep.Done {
		t.Errorf("second run = %+v, %v; want it skipped", rep, err)
	}
}

func keys(m map[string]EntityOut) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestFoldCreatesAnInboxWhenThereIsNone(t *testing.T) {
	w := foldSetup(t)
	a := newID()
	mustOK(t, push(t, w.s, w.u, w.d.list(w.later, "Look at later"), w.d.task(a, w.later, "One", "V", nil)))
	if rep, err := w.s.FoldIntoInbox(ctx); err != nil || rep.Tasks != 1 {
		t.Fatalf("FoldIntoInbox = %+v, %v", rep, err)
	}
	var inbox string
	for _, e := range w.entities(t) {
		if e.Type == merge.TypeList && str(e, "name") == "Inbox" {
			inbox = e.ID
		}
	}
	if inbox == "" {
		t.Fatal("no Inbox was created")
	}
	if len(w.live(t, inbox)) != 1 {
		t.Errorf("the task did not land in the new Inbox: %v", keys(w.live(t, inbox)))
	}
}

func TestFoldLeavesASharedListAlone(t *testing.T) {
	w := foldSetup(t)
	other := mkUser(t, w.s, "gus")
	od := newDev(t, "gus1")
	shared, a, mine := newID(), newID(), newID()
	mustOK(t, push(t, w.s, w.u, w.d.list(shared, "Look at later"), w.d.task(a, shared, "Family", "V", nil)))
	if err := w.s.SetMember(ctx, w.u.ID, shared, other.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	mustOK(t, push(t, w.s, other, od.task(mine, shared, "Gus adds", "W", nil)))
	rep, err := w.s.FoldIntoInbox(ctx)
	if err != nil || rep.Tasks != 0 || rep.Lists != 0 {
		t.Fatalf("FoldIntoInbox = %+v, %v; a shared list must be left alone", rep, err)
	}
	if len(w.live(t, shared)) != 2 {
		t.Errorf("the shared list lost tasks: %v", keys(w.live(t, shared)))
	}
}

// A run that stopped partway (after the copies, before the originals went) is finished by the next one without
// copying anything twice.
func TestFoldRunTwiceDoesNotDuplicate(t *testing.T) {
	w := foldSetup(t)
	a := newID()
	mustOK(t, push(t, w.s, w.u, w.d.list(w.inbox, "Inbox"), w.d.list(w.later, "Look at later"), w.d.task(a, w.later, "One", "V", nil)))
	owners, err := w.s.foldCandidates(ctx)
	if err != nil || len(owners) != 1 {
		t.Fatalf("candidates = %v, %v", owners, err)
	}
	// copy only, as if the server stopped before deleting the originals
	cats, err := w.s.foldCategoriesIn(ctx, w.u.ID, w.inbox)
	if err != nil {
		t.Fatal(err)
	}
	src := owners[0].sources[0]
	w.s.foldMoveList(ctx, w.u.ID, src, w.inbox, cats["look at later"])
	// then the full run, as at the next start
	if _, err := w.s.FoldIntoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(w.live(t, w.inbox)); got != 1 {
		t.Errorf("Inbox holds %d tasks, want 1", got)
	}
}

func TestFoldGivesEveryInboxTheDefaultCategories(t *testing.T) {
	w := foldSetup(t)
	mustOK(t, push(t, w.s, w.u, w.d.list(w.inbox, "Inbox")))
	if _, err := w.s.FoldIntoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"To review", "Look at later"} {
		if _, ok := w.categoryNamed(t, w.inbox, n); !ok {
			t.Errorf("Inbox has no %q category", n)
		}
	}
}

// What is left to fire comes along; what has been done with does not. The Inbox's own categories are reused by name,
// a task given to the owner stays theirs, and a deleted branch stays behind.
func TestFoldCarriesWhatIsLeftToFireAndReusesTheInboxsCategories(t *testing.T) {
	w := foldSetup(t)
	cat, once, acked, onDue, weekly, mine, parent, child := newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID()
	mustOK(t, push(t, w.s, w.u,
		w.d.list(w.inbox, "Inbox"),
		w.d.change(merge.TypeCategory, cat, "list_id", w.inbox, "name", "to REVIEW", "color", "rose", "position", "V"),
		w.d.list(w.review, "Needs Review"),
		w.d.task(once, w.review, "once", "A", nil), w.d.task(acked, w.review, "acked", "B", nil),
		w.d.task(onDue, w.review, "on due", "C", nil), w.d.task(weekly, w.review, "weekly", "D", nil),
		w.d.change(merge.TypeTask, mine, "list_id", w.review, "parent_id", nil, "title", "mine", "position", "E", "assignee", w.u.ID),
		w.d.task(parent, w.review, "deleted branch", "G", nil), w.d.task(child, w.review, "under it", "H", parent),
		w.d.change(merge.TypeReminder, merge.ReminderID(w.u.ID, once), "task_id", once, "remind_at", "2031-01-01T10:00:00Z"),
		w.d.change(merge.TypeReminder, merge.ReminderID(w.u.ID, acked), "task_id", acked, "remind_at", "2020-01-01T10:00:00Z", "acked_for", "2020-01-01T10:00:00Z"),
		w.d.change(merge.TypeReminder, merge.ReminderID(w.u.ID, onDue), "task_id", onDue, "remind_at", nil, "on_due", "07:00", "tz", "America/New_York"),
		w.d.change(merge.TypeReminder, merge.ReminderID(w.u.ID, weekly), "task_id", weekly, "remind_at", "2020-01-01T10:00:00Z", "acked_for", "2020-01-01T10:00:00Z", "repeat", "weekly", "tz", "America/New_York", "tz_mode", "fixed", "repeat_days", []int{1}),
	))
	mustOK(t, push(t, w.s, w.u, w.d.change(merge.TypeTask, parent, "deleted", true)))
	if _, err := w.s.FoldIntoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	in := w.live(t, w.inbox)
	if _, ok := in["under it"]; ok {
		t.Errorf("a subtask of a deleted task came along")
	}
	if got := str(in["once"], "category_id"); got != cat {
		t.Errorf("the Inbox's own To review category (any case) should be reused: %s, want %s", got, cat)
	}
	if str(in["mine"], "assignee") != w.u.ID {
		t.Errorf("a task given to the owner should stay theirs, got %q", str(in["mine"], "assignee"))
	}
	count := map[string]int{}
	for _, e := range w.entities(t) {
		if e.Type == merge.TypeReminder && string(e.Fields["deleted"].Value) != "true" {
			count[str(e, "task_id")]++
		}
	}
	for title, want := range map[string]int{"once": 1, "acked": 0, "on due": 1, "weekly": 1} {
		if got := count[in[title].ID]; got != want {
			t.Errorf("reminders on %q = %d, want %d", title, got, want)
		}
	}
}

// If someone cannot be finished (here their Inbox already has as many categories as one can), it is reported, the others
// are still done, and it is not recorded as finished so the next start tries again.
func TestFoldReportsAPersonItCannotFinishAndTriesAgain(t *testing.T) {
	w := foldSetup(t)
	mustOK(t, push(t, w.s, w.u, w.d.list(w.inbox, "Inbox")))
	for i := 0; i < merge.MaxCategories; i++ {
		mustOK(t, push(t, w.s, w.u, w.d.category(newID(), w.inbox, fmt.Sprintf("c%02d", i), "V")))
	}
	rep, err := w.s.FoldIntoInbox(ctx)
	if err == nil || rep.Failed != 1 {
		t.Fatalf("FoldIntoInbox = %+v, %v; want one failure", rep, err)
	}
	var done bool
	if err := w.s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, FoldMarker).Scan(&done); err != nil || done {
		t.Errorf("it must not be recorded as done (%v, %v)", done, err)
	}
}

// 1.30.1: everyone has an Inbox, made once for the people who had none and when a new account signs in for real.

func TestEnsureInboxMakesOneWithItsCategoriesOnce(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "ines")
	if has, err := s.hasInbox(ctx, u.ID); err != nil || has {
		t.Fatalf("a new person starts with no Inbox: %v %v", has, err)
	}
	for i := 0; i < 2; i++ { // the second call changes nothing
		if err := s.EnsureInbox(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	var inboxes, cats int
	for _, e := range pull(t, s, u, nil).Entities {
		if e.Type == merge.TypeList && str(e, "name") == "Inbox" {
			inboxes++
		}
		if e.Type == merge.TypeCategory {
			cats++
		}
	}
	if inboxes != 1 || cats != len(foldCategories) {
		t.Fatalf("%d Inboxes and %d categories", inboxes, cats)
	}
}

func TestEnsureInboxLeavesAPersonWhoAlreadyHasOne(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "ivo")
	d := newDev(t, "ivo1")
	id := newID()
	push(t, s, u, d.list(id, "inbox"))
	if err := s.EnsureInbox(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range pull(t, s, u, nil).Entities {
		if e.Type == merge.TypeList {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("they have %d lists, want just their own", n)
	}
}

func TestTheOneOffInboxStepIsRecordedAndOnlyRunsOnce(t *testing.T) {
	s := requireDB(t)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, InboxMarker); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, InboxMarker) })
	u := mkUser(t, s, "ida")
	if n, err := s.ensureInboxesFor(ctx, []string{u.ID}); err != nil || n != 1 {
		t.Fatalf("first run made %d: %v", n, err)
	}
	if has, _ := s.hasInbox(ctx, u.ID); !has {
		t.Fatal("no Inbox afterwards")
	}
	// a person who then deletes their Inbox is not given it back: the step is recorded
	if n, err := s.EnsureInboxes(ctx); err != nil || n != 0 {
		t.Fatalf("second run made %d: %v", n, err)
	}
}

func TestEnsureInboxesDoesNotRecordItselfWhenSomeoneFails(t *testing.T) {
	s := requireDB(t)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, InboxMarker); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, InboxMarker) })
	if _, err := s.ensureInboxesFor(ctx, []string{"not-a-uuid"}); err == nil {
		t.Fatal("a bad person should be reported")
	}
	var done bool
	_ = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, InboxMarker).Scan(&done)
	if done {
		t.Fatal("recorded as done although someone failed")
	}
}

func TestANewSignInGetsAnInboxAndALaterOneDoesNot(t *testing.T) {
	s := requireDB(t)
	sub := "sub-new-" + newID()
	u, err := s.UpsertUserAccess(ctx, sub, "nia"+newID()[:6], "Nia", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if has, _ := s.hasInbox(ctx, u.ID); !has {
		t.Fatal("a new person has no Inbox")
	}
	// they delete it: signing in again must not bring it back
	for _, e := range pull(t, s, u, nil).Entities {
		if e.Type == merge.TypeList {
			if _, err := s.db.ExecContext(ctx, `UPDATE entities SET fields = jsonb_set(fields, '{deleted}', '{"value":true,"stamp":"zzzzzzzzzzzzzzzz-0000-srv"}') WHERE type='list' AND id=$1`, e.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.UpsertUserAccess(ctx, sub, u.Username, "Nia", nil, false); err != nil {
		t.Fatal(err)
	}
	if has, _ := s.hasInbox(ctx, u.ID); has {
		t.Fatal("their deleted Inbox came back")
	}
}
