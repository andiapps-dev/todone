package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

// Integration tests need a real Postgres: the logic under test is row locking,
// per-list versioning and authorization SQL, which a mock cannot verify.
// Point PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE at a disposable database
// (PGDATABASE must contain "test": the tests drop and recreate their own schema).
// Without it each test skips rather than failing the run.
var testStore *Store

func TestMain(m *testing.M) {
	if dsn, ok := testDSN(); ok {
		if err := resetSchema(dsn); err != nil {
			fmt.Fprintf(os.Stderr, "test db reset failed: %v\n", err)
		} else if s, err := Open(dsn + " search_path=" + testSchema); err != nil {
			fmt.Fprintf(os.Stderr, "test db open failed: %v\n", err)
		} else {
			testStore = s
		}
	}
	if testStore == nil {
		fmt.Println("NOTE: store integration tests skipped - set PGHOST/PGUSER/PGPASSWORD/PGDATABASE (PGDATABASE must contain \"test\")")
	}
	code := m.Run()
	if testStore != nil {
		testStore.Close()
	}
	os.Exit(code)
}

func testDSN() (string, bool) {
	host, user, pw, name := os.Getenv("PGHOST"), os.Getenv("PGUSER"), os.Getenv("PGPASSWORD"), os.Getenv("PGDATABASE")
	if host == "" || user == "" || name == "" {
		return "", false
	}
	if !strings.Contains(strings.ToLower(name), "test") {
		fmt.Fprintf(os.Stderr, "refusing to run against %q: PGDATABASE must contain \"test\"\n", name)
		return "", false
	}
	port := os.Getenv("PGPORT")
	if port == "" {
		port = "5432"
	}
	ssl := os.Getenv("PGSSLMODE")
	if ssl == "" {
		ssl = "disable"
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s", host, port, user, pw, name, ssl), true
}

// Each test package owns its own schema inside the disposable database, so
// `go test ./...` (which runs packages in parallel) cannot make them trample
// each other.
const testSchema = "t_store"

func resetSchema(dsn string) error {
	s2, err := openRaw(dsn)
	if err != nil {
		return err
	}
	defer s2.Close()
	_, err = s2.Exec(`DROP SCHEMA IF EXISTS ` + testSchema + ` CASCADE; CREATE SCHEMA ` + testSchema)
	return err
}

// ---- helpers ----

func requireDB(t *testing.T) *Store {
	t.Helper()
	if testStore == nil {
		t.Skip("no test database configured")
	}
	if _, err := testStore.db.Exec(`TRUNCATE conflicts, entities, list_members, lists, users, blob_uploads CASCADE`); err != nil {
		t.Fatal(err)
	}
	// The store is shared by every test. One that moves its clock or turns attachments on and forgets to put them
	// back would make a later test (in a shuffled run, any test) see a clock a day ahead, or files it never made.
	testStore.now = time.Now
	testStore.SetAttachments(AttachmentSettings{})
	return testStore
}

var ctx = context.Background()

func mkUser(t *testing.T, s *Store, name string) User {
	t.Helper()
	u, err := s.UpsertUser(ctx, "sub-"+name, name, strings.ToUpper(name[:1])+name[1:])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

type dev struct{ clock *hlc.Clock }

func newDev(t *testing.T, node string) *dev {
	t.Helper()
	c, err := hlc.New(node)
	if err != nil {
		t.Fatal(err)
	}
	return &dev{clock: c}
}

func jv(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (d *dev) change(typ, id string, kv ...any) merge.Change {
	c := merge.Change{Type: typ, ID: id, Fields: map[string]merge.FieldState{}}
	for i := 0; i < len(kv); i += 2 {
		c.Fields[kv[i].(string)] = merge.FieldState{Value: jv(kv[i+1]), Stamp: d.clock.Now()}
	}
	return c
}

func newID() string { return uuid.NewString() }

func (d *dev) list(id, name string) merge.Change {
	return d.change(merge.TypeList, id, "name", name)
}
func (d *dev) task(id, listID, title, pos string, parent any) merge.Change {
	return d.change(merge.TypeTask, id, "list_id", listID, "parent_id", parent, "title", title, "position", pos)
}

func push(t *testing.T, s *Store, u User, cs ...merge.Change) []ChangeResult {
	t.Helper()
	res, err := s.Push(ctx, u.ID, cs)
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	return res
}

func mustOK(t *testing.T, res []ChangeResult) {
	t.Helper()
	for i, r := range res {
		if !r.OK {
			t.Fatalf("change %d (%s %s) rejected: %s", i, r.Type, r.ID, r.Error)
		}
	}
}

func pull(t *testing.T, s *Store, u User, cur map[string]int64) PullResult {
	t.Helper()
	r, err := s.Pull(ctx, u.ID, cur)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	return r
}

func titles(r PullResult) map[string]string {
	m := map[string]string{}
	for _, e := range r.Entities {
		if e.Type == merge.TypeTask {
			m[e.ID] = mustString(e.Fields["title"].Value)
		}
	}
	return m
}

// ---- tests ----

func TestCreateListAndPullEverything(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list, shop, banana := newID(), newID(), newID()

	mustOK(t, push(t, s, sam, d.list(list, "Groceries"), d.task(shop, list, "Shoprite", "V", nil), d.task(banana, list, "Banana", "V", shop)))

	r := pull(t, s, sam, nil)
	if len(r.Lists) != 1 || r.Lists[0].Role != "owner" || r.Lists[0].Version != 1 || r.Lists[0].Owner.Username != "sam" {
		t.Fatalf("lists = %+v", r.Lists)
	}
	if len(r.Entities) != 3 {
		t.Fatalf("want list + task + subtask, got %d", len(r.Entities))
	}
}

func TestIncrementalPullOnlyReturnsNewChanges(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list, a, b := newID(), newID(), newID()
	mustOK(t, push(t, s, sam, d.list(list, "L"), d.task(a, list, "A", "V", nil)))
	cursor := pull(t, s, sam, nil).Lists[0].Version

	mustOK(t, push(t, s, sam, d.task(b, list, "B", "W", nil)))
	r := pull(t, s, sam, map[string]int64{list: cursor})
	got := titles(r)
	if len(got) != 1 || got[b] != "B" {
		t.Fatalf("incremental pull returned %v, want only B", got)
	}
	// Up to date: nothing comes back.
	r = pull(t, s, sam, map[string]int64{list: r.Lists[0].Version})
	if len(r.Entities) != 0 {
		t.Fatalf("up-to-date pull returned %d entities", len(r.Entities))
	}
}

func TestRetryDoesNotBumpVersionOrDuplicate(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list, a := newID(), newID()
	batch := []merge.Change{d.list(list, "L"), d.task(a, list, "A", "V", nil)}
	mustOK(t, push(t, s, sam, batch...))
	v1 := pull(t, s, sam, nil).Lists[0].Version
	mustOK(t, push(t, s, sam, batch...)) // flaky network: the client re-sends
	r := pull(t, s, sam, nil)
	if r.Lists[0].Version != v1 || len(r.Entities) != 2 {
		t.Fatalf("retry changed state: version %d->%d, %d entities", v1, r.Lists[0].Version, len(r.Entities))
	}
}

func TestPrivateByDefaultAndSharing(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, task := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "Family"), ds.task(task, list, "Milk", "V", nil)))

	if r := pull(t, s, kim, nil); len(r.Lists) != 0 || len(r.Entities) != 0 {
		t.Fatalf("lists are private by default, kim sees %+v", r)
	}
	// Kim cannot write to it, and gets the same answer as for a missing list.
	res := push(t, s, kim, dk.task(newID(), list, "Sneaky", "W", nil))
	if res[0].OK || res[0].Error != "list not found" {
		t.Fatalf("outsider write: %+v", res[0])
	}

	if err := s.SetMember(ctx, sam.ID, list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	r := pull(t, s, kim, nil)
	if len(r.Lists) != 1 || r.Lists[0].Role != "editor" || len(r.Lists[0].Members) != 1 || r.Lists[0].Owner.Username != "sam" {
		t.Fatalf("shared list not visible with owner+collaborators: %+v", r.Lists)
	}
	mustOK(t, push(t, s, kim, dk.change(merge.TypeTask, task, "completed", true)))
}

func TestViewerIsReadOnlyAndOnlyOwnerManagesList(t *testing.T) {
	s := requireDB(t)
	sam, kid := mkUser(t, s, "sam"), mkUser(t, s, "kid")
	ds, dk := newDev(t, "samphone"), newDev(t, "kidphone")
	list, task := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "Chores"), ds.task(task, list, "Dishes", "V", nil)))
	if err := s.SetMember(ctx, sam.ID, list, kid.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if res := push(t, s, kid, dk.change(merge.TypeTask, task, "completed", true)); res[0].OK {
		t.Fatal("viewer was allowed to edit a task")
	}
	if res := push(t, s, kid, dk.change(merge.TypeList, list, "name", "Mine now")); res[0].OK {
		t.Fatal("viewer renamed the list")
	}
	if err := s.SetMember(ctx, kid.ID, list, kid.ID, "editor"); err != ErrForbidden {
		t.Fatalf("non-owner changed sharing: %v", err)
	}
	// An editor can edit tasks but still cannot rename the list.
	if err := s.SetMember(ctx, sam.ID, list, kid.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	mustOK(t, push(t, s, kid, dk.change(merge.TypeTask, task, "completed", true)))
	if res := push(t, s, kid, dk.change(merge.TypeList, list, "name", "Mine now")); res[0].OK {
		t.Fatal("editor renamed the list")
	}
}

func TestUnsharingTellsClientToDropTheList(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds := newDev(t, "samphone")
	list := newID()
	mustOK(t, push(t, s, sam, ds.list(list, "Family")))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "editor")
	cur := map[string]int64{list: pull(t, s, kim, nil).Lists[0].Version}

	if err := s.RemoveMember(ctx, sam.ID, list, kim.ID); err != nil {
		t.Fatal(err)
	}
	r := pull(t, s, kim, cur)
	if len(r.Lists) != 0 || len(r.Removed) != 1 || r.Removed[0] != list {
		t.Fatalf("expected removal notice, got %+v", r)
	}
}

func TestMemberCanLeaveButNotRemoveOthers(t *testing.T) {
	s := requireDB(t)
	sam, kim, lee := mkUser(t, s, "sam"), mkUser(t, s, "kim"), mkUser(t, s, "lee")
	ds := newDev(t, "samphone")
	list := newID()
	mustOK(t, push(t, s, sam, ds.list(list, "L")))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "editor")
	_ = s.SetMember(ctx, sam.ID, list, lee.ID, "editor")
	if err := s.RemoveMember(ctx, kim.ID, list, lee.ID); err != ErrForbidden {
		t.Fatalf("member removed someone else: %v", err)
	}
	if err := s.RemoveMember(ctx, kim.ID, list, kim.ID); err != nil {
		t.Fatalf("member could not leave: %v", err)
	}
}

func TestTasksNestToTheLimitAndNoFurther(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list := newID()
	mustOK(t, push(t, s, sam, d.list(list, "L")))

	// A chain as deep as the limit is accepted, one task at a time...
	parent := any(nil)
	var chain []string
	for depth := 1; depth <= merge.MaxTaskDepth; depth++ {
		id := newID()
		mustOK(t, push(t, s, sam, d.task(id, list, "level", "V", parent)))
		chain = append(chain, id)
		parent = id
	}
	// ...and one level more is refused, with a message that says what the limit is.
	res := push(t, s, sam, d.task(newID(), list, "too deep", "V", chain[len(chain)-1]))
	if res[0].OK || !strings.Contains(res[0].Error, fmt.Sprintf("at most %d levels", merge.MaxTaskDepth)) {
		t.Fatalf("one level too many was not refused as expected: %+v", res[0])
	}
	// The limit is about depth, not about how many tasks: siblings at the deepest level are fine, and so is
	// another branch that goes just as deep.
	mustOK(t, push(t, s, sam, d.task(newID(), list, "sibling", "W", chain[len(chain)-2])))
	other := newID()
	mustOK(t, push(t, s, sam, d.task(other, list, "second branch", "W", nil)))
	mustOK(t, push(t, s, sam, d.task(newID(), list, "b2", "V", other)))

	res = push(t, s, sam, d.task(newID(), list, "orphan", "V", newID()))
	if res[0].OK {
		t.Fatal("subtask with a nonexistent parent accepted")
	}
}

func TestAWholeBranchMayArriveInOnePush(t *testing.T) {
	// A phone that built a tree offline sends it all at once, parents first. Depth is judged against what the
	// earlier changes in the same push have just created.
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list := newID()
	ids := make([]string, merge.MaxTaskDepth+1)
	for i := range ids {
		ids[i] = newID()
	}
	changes := []merge.Change{d.list(list, "L"), d.task(ids[0], list, "1", "V", nil)}
	for i := 1; i < len(ids); i++ {
		changes = append(changes, d.task(ids[i], list, "n", "V", ids[i-1]))
	}
	res := push(t, s, sam, changes...)
	for i := 0; i <= merge.MaxTaskDepth; i++ { // the list, then every depth up to the limit
		if !res[i].OK {
			t.Fatalf("change %d refused: %+v", i, res[i])
		}
	}
	last := res[merge.MaxTaskDepth+1]
	if last.OK || !strings.Contains(last.Error, fmt.Sprintf("at most %d levels", merge.MaxTaskDepth)) {
		t.Fatalf("the level past the limit in the same push: %+v", last)
	}
}

func TestCannotAttachSubtaskToAnotherListsTask(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	samList, samTask, kimList := newID(), newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(samList, "Sam's"), ds.task(samTask, samList, "Private", "V", nil)))
	mustOK(t, push(t, s, kim, dk.list(kimList, "Kim's")))

	res := push(t, s, kim, dk.task(newID(), kimList, "Planted", "V", samTask))
	if res[0].OK {
		t.Fatal("kim attached a subtask to a task in sam's private list")
	}
}

// The authorization hole to guard: an editor of list X claims list_id=X while
// naming an entity that really lives in list Y.
func TestCannotWriteAnotherListsEntityByClaimingYourOwn(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	samList, samTask, kimList := newID(), newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(samList, "Sam's"), ds.task(samTask, samList, "Secret", "V", nil)))
	mustOK(t, push(t, s, kim, dk.list(kimList, "Kim's")))

	// Same task id, but claiming it lives in kim's list.
	res := push(t, s, kim, dk.change(merge.TypeTask, samTask, "list_id", kimList, "title", "Hacked", "position", "V", "parent_id", nil))
	if res[0].OK {
		t.Fatal("cross-list write accepted")
	}
	// Update without list_id resolves to sam's list, where kim has no access.
	res = push(t, s, kim, dk.change(merge.TypeTask, samTask, "title", "Hacked"))
	if res[0].OK {
		t.Fatal("write to a list kim cannot access accepted")
	}
	if got := titles(pull(t, s, sam, nil))[samTask]; got != "Secret" {
		t.Fatalf("sam's task title is now %q", got)
	}
}

func TestCannotHijackSomeoneElsesListByReusingItsID(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list := newID()
	mustOK(t, push(t, s, sam, ds.list(list, "Sam's")))
	if res := push(t, s, kim, dk.list(list, "Kim's now")); res[0].OK {
		t.Fatal("kim created a list with sam's id")
	}
	r := pull(t, s, sam, nil)
	if r.Lists[0].Owner.Username != "sam" {
		t.Fatal("ownership changed")
	}
}

func TestRemindersArePersonal(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, task, remSam, remKim := newID(), newID(), newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "L"), ds.task(task, list, "Call mom", "V", nil)))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "viewer") // even read-only members can set their own reminders

	mustOK(t, push(t, s, sam, ds.change(merge.TypeReminder, remSam, "task_id", task, "remind_at", "2026-12-01T09:00:00Z")))
	mustOK(t, push(t, s, kim, dk.change(merge.TypeReminder, remKim, "task_id", task, "remind_at", "2026-12-02T09:00:00Z")))

	count := func(u User) (n int, id string) {
		for _, e := range pull(t, s, u, nil).Entities {
			if e.Type == merge.TypeReminder {
				n, id = n+1, e.ID
			}
		}
		return
	}
	if n, id := count(sam); n != 1 || id != remSam {
		t.Fatalf("sam sees %d reminders (%s)", n, id)
	}
	if n, id := count(kim); n != 1 || id != remKim {
		t.Fatalf("kim sees %d reminders (%s)", n, id)
	}
	if res := push(t, s, kim, dk.change(merge.TypeReminder, remSam, "remind_at", nil)); res[0].OK {
		t.Fatal("kim edited sam's reminder")
	}
}

func TestListSettingsArePersonal(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, other := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "L"), ds.list(other, "Other")))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "viewer") // even read-only members have their own settings

	prefSam, prefKim := merge.ListPrefID(sam.ID, list), merge.ListPrefID(kim.ID, list)
	mustOK(t, push(t, s, sam, ds.change(merge.TypeListPref, prefSam, "list_id", list, "pinned", true, "color", "red")))
	mustOK(t, push(t, s, kim, dk.change(merge.TypeListPref, prefKim, "list_id", list, "archived", true)))

	seen := func(u User) (ids []string) {
		for _, e := range pull(t, s, u, nil).Entities {
			if e.Type == merge.TypeListPref {
				ids = append(ids, e.ID)
			}
		}
		return
	}
	if ids := seen(sam); len(ids) != 1 || ids[0] != prefSam {
		t.Fatalf("sam sees %v, want only his own", ids)
	}
	if ids := seen(kim); len(ids) != 1 || ids[0] != prefKim {
		t.Fatalf("kim sees %v, want only her own", ids)
	}

	for name, c := range map[string]merge.Change{
		"editing someone else's settings": dk.change(merge.TypeListPref, prefSam, "pinned", false),
		"a settings id that is not mine":  dk.change(merge.TypeListPref, newID(), "list_id", list, "pinned", true),
		"an unknown colour":               dk.change(merge.TypeListPref, prefKim, "color", "magenta"),
		"a list I cannot see":             dk.change(merge.TypeListPref, merge.ListPrefID(kim.ID, other), "list_id", other, "pinned", true),
	} {
		if res := push(t, s, kim, c); res[0].OK {
			t.Fatalf("accepted %s", name)
		}
	}
}

// Both orders are made to happen: which of two edits is later used to depend on whether they fell in the same
// millisecond, and the test passed only when they did.
func TestConflictIsStoredAndShownToTheLoser(t *testing.T) {
	for _, c := range []struct {
		name string
		gap  time.Duration // how long after Sam's edit Kim's is made
	}{{"Kim renames it later", time.Second}, {"Sam renames it later", -time.Second}} {
		t.Run(c.name, func(t *testing.T) { conflictShownToTheLoser(t, c.gap) })
	}
}

func conflictShownToTheLoser(t *testing.T, gap time.Duration) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	base := time.Now().Add(-time.Minute)
	at := base
	clock := func(node string) *dev {
		h, err := hlc.NewWithNow(node, func() time.Time { return at })
		if err != nil {
			t.Fatal(err)
		}
		return &dev{clock: h}
	}
	ds, dk := clock("samphone"), clock("kimphone")
	list, task := newID(), newID()
	made := ds.task(task, list, "Dinner", "V", nil)
	mustOK(t, push(t, s, sam, ds.list(list, "L"), made))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "editor")

	// Both rename it offline, each having seen "Dinner" (as the apps say, in `base`) and neither the other's name.
	at = base.Add(10 * time.Second)
	fromSam := ds.change(merge.TypeTask, task, "title", "Pizza")
	at = at.Add(gap)
	fromKim := dk.change(merge.TypeTask, task, "title", "Tacos")
	for _, c := range []merge.Change{fromSam, fromKim} {
		f := c.Fields["title"]
		f.Base = made.Fields["title"].Stamp
		c.Fields["title"] = f
	}
	loserUser, loserVal, first, second := kim, "Tacos", fromSam, fromKim
	if hlc.Compare(fromKim.Fields["title"].Stamp, fromSam.Fields["title"].Stamp) > 0 {
		loserUser, loserVal, first, second = sam, "Pizza", fromKim, fromSam
	}
	winnerUser := sam
	if loserUser.ID == sam.ID {
		winnerUser = kim
	}
	mustOK(t, push(t, s, winnerUser, first))
	res := push(t, s, loserUser, second)
	mustOK(t, res)
	if res[0].Conflicts != 1 {
		t.Fatalf("conflicts reported = %d", res[0].Conflicts)
	}
	cs, err := s.Conflicts(ctx, loserUser.ID)
	if err != nil || len(cs) != 1 || cs[0].Field != "title" || cs[0].LoserValue != `"`+loserVal+`"` {
		t.Fatalf("conflicts = %+v err=%v", cs, err)
	}
	if other, _ := s.Conflicts(ctx, winnerUser.ID); len(other) != 0 {
		t.Fatal("the winner should not be notified")
	}
	if err := s.DismissConflict(ctx, loserUser.ID, cs[0].ID); err != nil {
		t.Fatal(err)
	}
	if cs, _ := s.Conflicts(ctx, loserUser.ID); len(cs) != 0 {
		t.Fatal("dismissed conflict still listed")
	}
}

func TestOneBadChangeDoesNotBlockTheRest(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list, a, b := newID(), newID(), newID()
	res := push(t, s, sam, d.list(list, "L"),
		d.task(a, list, "", "V", nil), // invalid: empty title
		d.task(b, list, "Fine", "W", nil))
	if !res[0].OK || res[1].OK || !res[2].OK {
		t.Fatalf("results = %+v", res)
	}
	if got := titles(pull(t, s, sam, nil)); len(got) != 1 || got[b] != "Fine" {
		t.Fatalf("got %v", got)
	}
}

// Many devices writing the same list at once: no lost updates, and versions
// stay gap-free so an incremental cursor can never skip a change.
func TestConcurrentPushesKeepVersionsGapFree(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	setup := newDev(t, "setup")
	list := newID()
	mustOK(t, push(t, s, sam, setup.list(list, "Busy")))
	_ = s.SetMember(ctx, sam.ID, list, mkUser(t, s, "kim").ID, "editor")

	const n = 25
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := newDev(t, fmt.Sprintf("dev%d", i))
			res, err := s.Push(ctx, sam.ID, []merge.Change{d.task(newID(), list, fmt.Sprintf("item %d", i), "V", nil)})
			if err == nil && !res[0].OK {
				err = fmt.Errorf("rejected: %s", res[0].Error)
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	r := pull(t, s, sam, nil)
	if len(titles(r)) != n {
		t.Fatalf("lost writes: %d of %d tasks", len(titles(r)), n)
	}
	if r.Lists[0].Version != n+1 {
		t.Fatalf("version = %d, want %d (one per push, no gaps)", r.Lists[0].Version, n+1)
	}
	// Every rev from 1..n+1 is used exactly once.
	seen := map[int64]int{}
	for _, e := range r.Entities {
		seen[e.Rev]++
	}
	for v := int64(1); v <= n+1; v++ {
		if seen[v] != 1 {
			t.Fatalf("rev %d used %d times: %v", v, seen[v], seen)
		}
	}
}

// A client that pulls repeatedly while others write must end with every row.
func TestIncrementalCursorNeverMissesAChange(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	setup := newDev(t, "setup")
	list := newID()
	mustOK(t, push(t, s, sam, setup.list(list, "Busy")))

	const n = 30
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				d := newDev(t, fmt.Sprintf("w%d", i))
				s.Push(ctx, sam.ID, []merge.Change{d.task(newID(), list, fmt.Sprintf("t%d", i), "V", nil)})
			}(i)
		}
		wg.Wait()
	}()

	have := map[string]string{}
	cursors := map[string]int64{}
	finished := false
	for rounds := 0; rounds < 500; rounds++ {
		r := pull(t, s, sam, cursors)
		for id, title := range titles(r) {
			have[id] = title
		}
		for _, l := range r.Lists {
			cursors[l.ID] = l.Version
		}
		if finished && len(have) == n {
			break
		}
		select {
		case <-done:
			finished = true
		default:
		}
	}
	if len(have) != n {
		t.Fatalf("incremental pulls saw %d of %d tasks", len(have), n)
	}
}

func TestMigrationsAreIdempotent(t *testing.T) {
	requireDB(t)
	if err := testStore.migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

// ---- security regressions ----

func TestAnEditorCannotSquatAnotherMembersReminderID(t *testing.T) {
	// Reminder ids are derived from (user, task), so any list member can compute
	// someone else's. Creating a row with it first would block that person from
	// ever setting a reminder on the task.
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, task := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "L"), ds.task(task, list, "Call mom", "V", nil)))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "editor")

	samsID := merge.ReminderID(sam.ID, task)
	if res := push(t, s, kim, dk.change(merge.TypeReminder, samsID, "task_id", task, "remind_at", "2026-12-01T09:00:00Z")); res[0].OK {
		t.Fatal("kim created a reminder under the id reserved for sam")
	}
	mustOK(t, push(t, s, sam, ds.change(merge.TypeReminder, samsID, "task_id", task, "remind_at", "2026-12-01T09:00:00Z")))
	mustOK(t, push(t, s, kim, dk.change(merge.TypeReminder, merge.ReminderID(kim.ID, task), "task_id", task, "remind_at", "2026-12-02T09:00:00Z")))
}

func TestConflictsStopWhenYouLoseAccessToTheList(t *testing.T) {
	// The inbox shows the value that beat yours, i.e. another person's data. Once
	// you have been removed from the list it must not keep serving it.
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, task := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "L"), ds.task(task, list, "Dinner", "V", nil)))
	_ = s.SetMember(ctx, sam.ID, list, kim.ID, "editor")
	// Sam's edit is stamped after Kim's, so Kim's concurrent edit loses.
	fromKim := dk.change(merge.TypeTask, task, "title", "Tacos")
	ds.clock.Observe(fromKim.Fields["title"].Stamp)
	fromSam := ds.change(merge.TypeTask, task, "title", "Pizza")
	mustOK(t, push(t, s, sam, fromSam))
	mustOK(t, push(t, s, kim, fromKim))
	if cs, _ := s.Conflicts(ctx, kim.ID); len(cs) != 1 {
		t.Fatalf("setup: want 1 conflict, got %d", len(cs))
	}
	_ = s.RemoveMember(ctx, sam.ID, list, kim.ID)
	if cs, _ := s.Conflicts(ctx, kim.ID); len(cs) != 0 {
		t.Fatalf("a removed member still sees %d conflicts carrying the list's data", len(cs))
	}
}

func TestATextWithANulByteIsRejectedNotAServerError(t *testing.T) {
	// Postgres cannot store \u0000 in jsonb; it must be refused as bad input
	// rather than failing the whole request.
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	ds := newDev(t, "samphone")
	list, task := newID(), newID()
	res, err := s.Push(ctx, sam.ID, []merge.Change{ds.list(list, "L"), ds.task(task, list, "bad\x00title", "V", nil)})
	if err != nil {
		t.Fatalf("a NUL byte in a title made the push fail outright: %v", err)
	}
	if res[1].OK {
		t.Fatal("a title with a NUL byte was accepted")
	}
	if !res[0].OK {
		t.Fatalf("the good change was dropped too: %s", res[0].Error)
	}
}
