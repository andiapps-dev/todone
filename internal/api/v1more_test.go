package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

// The second half of the public API: keys limited to lists, tasks across lists, the Trash, members, categories,
// the Idempotency-Key guard, rate-limit headers, and key rename / rotate.

func (p *person) mintLimited(label string, lists []string, scopes ...string) keyOut {
	p.e.t.Helper()
	r := p.do("POST", "/api/v1/keys", map[string]any{"label": label, "scopes": scopes, "lists": lists})
	if r.code != 201 {
		p.e.t.Fatalf("mint limited key: %d %s", r.code, r.body)
	}
	var out keyOut
	r.json(p.e.t, &out)
	return out
}

func TestV1AKeyLimitedToListsSeesAndTouchesOnlyThose(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	full := e.apiAs(sam, "write")
	in, out := full.newList("Inside"), full.newList("Outside")
	inTask := full.newTask(in.ID, map[string]any{"title": "in task"})
	outTask := full.newTask(out.ID, map[string]any{"title": "out task"})

	k := sam.mintLimited("limited", []string{in.ID}, "write")
	a := &api{t: t, e: e, key: k.Token}

	var me struct {
		Lists []string `json:"lists"`
	}
	a.mustJSON("GET", "/api/v1/me", nil, 200, &me)
	if len(me.Lists) != 1 || me.Lists[0] != in.ID {
		t.Fatalf("me.lists = %v", me.Lists)
	}
	var fm struct {
		Lists []string `json:"lists"`
	}
	full.mustJSON("GET", "/api/v1/me", nil, 200, &fm)
	if fm.Lists != nil {
		t.Errorf("an unlimited key reports lists: %v", fm.Lists)
	}

	var ls struct{ Lists []store.RList }
	a.mustJSON("GET", "/api/v1/lists", nil, 200, &ls)
	if len(ls.Lists) != 1 || ls.Lists[0].ID != in.ID {
		t.Errorf("lists = %+v", ls.Lists)
	}
	for _, c := range []struct {
		m, p string
		b    any
	}{
		{"GET", "/api/v1/lists/" + out.ID, nil},
		{"GET", "/api/v1/lists/" + out.ID + "/tasks", nil},
		{"POST", "/api/v1/lists/" + out.ID + "/tasks", map[string]any{"title": "x"}},
		{"GET", "/api/v1/tasks/" + outTask.ID, nil},
		{"PATCH", "/api/v1/tasks/" + outTask.ID, map[string]any{"title": "x"}},
		{"DELETE", "/api/v1/tasks/" + outTask.ID, nil},
		{"POST", "/api/v1/tasks/" + outTask.ID + "/reminders", map[string]any{"remindAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "tz": "UTC", "tzMode": "fixed"}},
	} {
		if r := a.do(c.m, c.p, c.b); r.code != 404 {
			t.Errorf("%s %s outside the key's lists: %d", c.m, c.p, r.code)
		}
	}
	if r := a.do("GET", "/api/v1/tasks/"+inTask.ID, nil); r.code != 200 {
		t.Errorf("inside task: %d", r.code)
	}
	// the key cannot make lists
	if r := a.do("POST", "/api/v1/lists", map[string]any{"name": "new"}); r.code != 403 {
		t.Errorf("a limited key made a list: %d", r.code)
	}
	// the all-lists feed shows only its list
	var all taskPage
	a.mustJSON("GET", "/api/v1/tasks", nil, 200, &all)
	if got := titles(all.Tasks); len(got) != 1 || got[0] != "in task" {
		t.Errorf("tasks = %v", got)
	}
	// changes hide the other list too
	var ch struct {
		Lists   []store.RList `json:"lists"`
		Removed []string      `json:"removed"`
	}
	a.mustJSON("GET", "/api/v1/changes", nil, 200, &ch)
	for _, l := range ch.Lists {
		if l.ID == out.ID {
			t.Errorf("changes leak the other list")
		}
	}
	// capture: targets are filtered; a new list is refused; say is refused
	var tg struct {
		Lists []struct{ ID string } `json:"lists"`
	}
	ka := sam.mintLimited("cap", []string{in.ID}, "capture")
	if r := e.bearer(ka.Token, "GET", "/api/capture/targets", nil); r.code == 200 {
		r.json(t, &tg)
		for _, l := range tg.Lists {
			if l.ID == out.ID {
				t.Errorf("capture targets leak the other list")
			}
		}
	}
	if r := e.bearer(ka.Token, "POST", "/api/capture", map[string]any{"title": "x", "newList": "Brand new list", "url": "https://example.com/x"}); r.code != 403 {
		t.Errorf("capture into a new list: %d %s", r.code, r.body)
	}
	if r := e.bearer(ka.Token, "POST", "/api/capture", map[string]any{"title": "ok", "url": "https://example.com/ok", "listId": in.ID}); r.code >= 300 {
		t.Errorf("capture into an allowed list: %d %s", r.code, r.body)
	}
	if r := e.bearer(ka.Token, "POST", "/api/capture", map[string]any{"title": "no", "url": "https://example.com/no", "listId": out.ID}); r.code < 400 {
		t.Errorf("capture into another list: %d %s", r.code, r.body)
	}
	if r := e.bearer(ka.Token, "POST", "/api/say", map[string]any{"text": "buy milk"}); r.code != 403 && r.code != 404 {
		t.Errorf("say with a limited key: %d %s", r.code, r.body)
	}

	// Bad lists at creation.
	for name, lists := range map[string][]string{
		"empty":   {},
		"unknown": {newID()},
		"many":    manyIDs(51),
	} {
		if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": name, "scopes": []string{"read"}, "lists": lists}); r.code != 400 && r.code != 404 {
			t.Errorf("%s lists: %d %s", name, r.code, r.body)
		}
	}
	// Someone else's list cannot be named.
	kim := e.signIn("kim")
	kl := e.apiAs(kim, "write").newList("Kim's")
	if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "x", "scopes": []string{"read"}, "lists": []string{kl.ID}}); r.code < 400 {
		t.Errorf("a key limited to someone else's list: %d", r.code)
	}
}

func manyIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = newID()
	}
	return out
}

func TestV1AKeyPausesWhenItsOwnerHasNotSignedInForAWhile(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	signedIn := func() {
		if _, err := testStore.UpsertUserAccess(context.Background(), "sub-sam", "sam", "Sam", nil, false); err != nil {
			t.Fatal(err)
		}
	}
	signedIn()
	testStore.SetSessionMaxAge(30 * 24 * time.Hour)
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now); testStore.SetSessionMaxAge(0) })
	k := sam.mintKey("k", "read")
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("fresh: %d", r.code)
	}
	now = now.Add(31 * 24 * time.Hour)
	r := e.bearer(k.Token, "GET", "/api/v1/me", nil)
	if r.code != 401 {
		t.Fatalf("after the owner has been away: %d", r.code)
	}
	assertEnvelope(t, "paused", r, "owner_signin_required")
	// signing in again brings it back
	signedIn()
	now = time.Now()
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Errorf("after signing in again: %d %s", r.code, r.body)
	}
	// the same on a data route the app's capture uses
	now = now.Add(31 * 24 * time.Hour)
	if r := e.bearer(k.Token, "GET", "/api/v1/lists", nil); r.code != 401 {
		t.Errorf("lists: %d", r.code)
	}
}

func TestV1IdempotencyKeyReusedForADifferentRequestIsRefused(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("L")
	first := a.newTask(l.ID, map[string]any{"title": "one"}, "Idempotency-Key", "abc-1")
	var again store.RTask
	a.mustJSON("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "one"}, 200, &again, "Idempotency-Key", "abc-1")
	if first.ID != again.ID {
		t.Fatalf("a retry made a second task")
	}
	r := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "two"}, "Idempotency-Key", "abc-1")
	if r.code != 422 {
		t.Fatalf("same key, different body: %d %s", r.code, r.body)
	}
	assertEnvelope(t, "mismatch", r, "idempotency_mismatch")
	// the same key on another route is its own thing
	if r := a.do("POST", "/api/v1/lists", map[string]any{"name": "Z"}, "Idempotency-Key", "abc-1"); r.code != 201 {
		t.Errorf("another route: %d %s", r.code, r.body)
	}
	if r := a.do("POST", "/api/v1/lists", map[string]any{"name": "Y"}, "Idempotency-Key", "abc-1"); r.code != 422 {
		t.Errorf("list mismatch: %d", r.code)
	}
	// reminders and categories
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "C"}, "Idempotency-Key", "cat-1"); r.code != 201 {
		t.Errorf("category: %d %s", r.code, r.body)
	}
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "C"}, "Idempotency-Key", "cat-1"); r.code != 200 {
		t.Errorf("category retry: %d %s", r.code, r.body)
	}
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "D"}, "Idempotency-Key", "cat-1"); r.code != 422 {
		t.Errorf("category mismatch: %d", r.code)
	}
	// a caller-supplied id is already safe, so nothing is held
	id := newID()
	a.newTask(l.ID, map[string]any{"id": id, "title": "x"}, "Idempotency-Key", "own-id")
	// A key older than a day is forgotten, so reusing it is no longer called a mismatch.
	now := time.Now().Add(store.IdempotencyHold*time.Hour + time.Minute)
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now) })
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/tasks", map[string]any{"title": "two"}, "Idempotency-Key", "abc-1"); r.code == 422 {
		t.Errorf("after a day: %d %s", r.code, r.body)
	}
}

func TestV1RateLimitHeadersSayWhatIsLeft(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	e.srv.keyReads = newLimiter(5, 0.001)
	a := e.apiAs(sam, "read")
	r := a.do("GET", "/api/v1/me", nil)
	if r.h.Get("RateLimit-Limit") != "5" || r.h.Get("RateLimit-Remaining") != "4" || r.h.Get("RateLimit-Reset") == "" {
		t.Errorf("headers: %v", r.h)
	}
	r = a.do("GET", "/api/v1/me", nil)
	if r.h.Get("RateLimit-Remaining") != "3" {
		t.Errorf("remaining after two: %q", r.h.Get("RateLimit-Remaining"))
	}
}

func TestV1KeysShareOnePersonalReadAllowance(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	e.srv.personKeyReads = newLimiter(4, 0.001)
	var ks []*api
	for i := 0; i < 3; i++ {
		ks = append(ks, e.apiAs(sam, "read"))
	}
	got429 := false
	for i := 0; i < 8; i++ {
		r := ks[i%3].do("GET", "/api/v1/me", nil)
		if r.code == 429 {
			got429 = true
			assertEnvelope(t, "person limit", r, "rate_limited")
			if r.h.Get("Retry-After") == "" {
				t.Error("no Retry-After")
			}
		}
	}
	if !got429 {
		t.Error("three keys together were never slowed")
	}
	if r := sam.do("GET", "/api/me", nil); r.code != 200 {
		t.Errorf("the app was slowed: %d", r.code)
	}
}

func TestV1TasksAcrossListsPageInOrderAndFilter(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l1, l2 := a.newList("A"), a.newList("B")
	for i := 0; i < 3; i++ {
		a.newTask(l1.ID, map[string]any{"title": fmt.Sprintf("a%d", i)})
		a.newTask(l2.ID, map[string]any{"title": fmt.Sprintf("b%d", i)})
	}
	done := a.newTask(l2.ID, map[string]any{"title": "finished"})
	a.mustJSON("PATCH", "/api/v1/tasks/"+done.ID, map[string]any{"completed": true}, 200, nil)
	// every task is seen, finished or not; the filter narrows it

	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		var pg taskPage
		path := "/api/v1/tasks?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		a.mustJSON("GET", path, nil, 200, &pg)
		pages++
		for _, tk := range pg.Tasks {
			if seen[tk.ID] {
				t.Fatalf("repeated %s", tk.Title)
			}
			seen[tk.ID] = true
		}
		if pg.Next == nil {
			break
		}
		cursor = *pg.Next
		if pages > 10 {
			t.Fatal("never ends")
		}
	}
	if len(seen) != 7 || pages < 3 {
		t.Errorf("saw %d tasks in %d pages ", len(seen), pages)
	}
	var pg taskPage
	a.mustJSON("GET", "/api/v1/tasks?done=true", nil, 200, &pg)
	if got := titles(pg.Tasks); len(got) != 1 || got[0] != "finished" {
		t.Errorf("completed = %v", got)
	}
	if r := a.do("GET", "/api/v1/tasks?cursor=%21%21", nil); r.code != 400 {
		t.Errorf("a bad cursor: %d", r.code)
	}
	if r := a.do("GET", "/api/v1/tasks?limit=0", nil); r.code != 400 {
		t.Errorf("limit 0: %d", r.code)
	}
	// someone else's lists never show
	kim := e.signIn("kim")
	e.apiAs(kim, "write").newList("Private")
	var mine struct{ Lists []store.RList }
	a.mustJSON("GET", "/api/v1/lists", nil, 200, &mine)
	if len(mine.Lists) != 2 {
		t.Errorf("lists = %d", len(mine.Lists))
	}
}

func TestV1TrashListsAndRestores(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	r := e.apiAs(sam, "read")
	l := a.newList("L")
	parent := a.newTask(l.ID, map[string]any{"title": "parent"})
	a.mustJSON("POST", "/api/v1/tasks/"+parent.ID+"/subtasks", map[string]any{"title": "child"}, 201, nil)
	lone := a.newTask(l.ID, map[string]any{"title": "lone"})
	a.mustJSON("DELETE", "/api/v1/tasks/"+parent.ID, nil, 204, nil)
	a.mustJSON("DELETE", "/api/v1/tasks/"+lone.ID, nil, 204, nil)

	var tr store.Trash
	r.mustJSON("GET", "/api/v1/trash", nil, 200, &tr)
	if len(tr.Tasks) < 2 || len(tr.Lists) != 0 {
		t.Fatalf("trash = %d tasks %d lists", len(tr.Tasks), len(tr.Lists))
	}
	if x := r.do("POST", "/api/v1/tasks/"+parent.ID+"/restore", nil); x.code != 403 {
		t.Errorf("restore with a read key: %d", x.code)
	}
	var back store.RTask
	a.mustJSON("POST", "/api/v1/tasks/"+parent.ID+"/restore", nil, 200, &back)
	if back.ID != parent.ID {
		t.Errorf("restored %s", back.ID)
	}
	var pg taskPage
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/tasks", nil, 200, &pg)
	if len(pg.Tasks) != 2 {
		t.Errorf("after restore: %v", titles(pg.Tasks))
	}
	// restoring something that was never deleted is harmless
	a.mustJSON("POST", "/api/v1/tasks/"+parent.ID+"/restore", nil, 200, nil)
	// unknown
	if x := a.do("POST", "/api/v1/tasks/"+newID()+"/restore", nil); x.code != 404 {
		t.Errorf("unknown task: %d", x.code)
	}

	// A deleted list takes its tasks; they cannot come back on their own.
	a.mustJSON("DELETE", "/api/v1/lists/"+l.ID, nil, 204, nil)
	r.mustJSON("GET", "/api/v1/trash", nil, 200, &tr)
	if len(tr.Lists) != 1 || tr.Lists[0].ID != l.ID {
		t.Fatalf("trash lists = %+v", tr.Lists)
	}
	if x := a.do("POST", "/api/v1/tasks/"+lone.ID+"/restore", nil); x.code != 409 {
		t.Errorf("restore into a trashed list: %d %s", x.code, x.body)
	}
	var rl store.RList
	a.mustJSON("POST", "/api/v1/lists/"+l.ID+"/restore", nil, 200, &rl)
	if rl.ID != l.ID {
		t.Errorf("restored list %s", rl.ID)
	}
	a.mustJSON("POST", "/api/v1/tasks/"+lone.ID+"/restore", nil, 200, nil)
	if x := a.do("POST", "/api/v1/lists/"+newID()+"/restore", nil); x.code != 404 {
		t.Errorf("unknown list: %d", x.code)
	}
	// someone else cannot restore it
	kim := e.signIn("kim")
	ka := e.apiAs(kim, "write")
	if x := ka.do("POST", "/api/v1/tasks/"+lone.ID+"/restore", nil); x.code != 404 {
		t.Errorf("a stranger restored: %d", x.code)
	}
	if x := ka.do("POST", "/api/v1/lists/"+l.ID+"/restore", nil); x.code != 404 {
		t.Errorf("a stranger restored a list: %d", x.code)
	}
}

func TestV1MembersAndCategories(t *testing.T) {
	e := newEnv(t)
	sam, kim, vic := e.signIn("sam"), e.signIn("kim"), e.signIn("vic")
	a := e.apiAs(sam, "write")
	l := a.newList("Shared")
	sam.share(l.ID, kim, "editor")
	sam.share(l.ID, vic, "viewer")

	var m struct {
		Owner   any
		Members []map[string]any
	}
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/members", nil, 200, &m)
	if len(m.Members) != 2 {
		t.Errorf("members = %v", m.Members)
	}
	ka := e.apiAs(kim, "read")
	ka.mustJSON("GET", "/api/v1/lists/"+l.ID+"/members", nil, 200, nil)
	stranger := e.apiAs(e.signIn("zed"), "read")
	if r := stranger.do("GET", "/api/v1/lists/"+l.ID+"/members", nil); r.code != 404 {
		t.Errorf("stranger: %d", r.code)
	}

	// categories: the owner and an editor change them, a viewer cannot
	var c store.RCategory
	a.mustJSON("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "Home", "color": "blue"}, 201, &c)
	if c.Name != "Home" || c.ListID != l.ID {
		t.Fatalf("category = %+v", c)
	}
	a.mustJSON("PATCH", "/api/v1/categories/"+c.ID, map[string]any{"name": "House"}, 200, &c)
	if c.Name != "House" || c.Color != "blue" {
		t.Errorf("patched = %+v", c)
	}
	ke := e.apiAs(kim, "write")
	ve := e.apiAs(vic, "write")
	if r := ve.do("PATCH", "/api/v1/categories/"+c.ID, map[string]any{"name": "No"}); r.code != 403 {
		t.Errorf("viewer patch: %d", r.code)
	}
	if r := ve.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "No"}); r.code != 403 {
		t.Errorf("viewer create: %d", r.code)
	}
	if r := ve.do("DELETE", "/api/v1/categories/"+c.ID, nil); r.code != 403 {
		t.Errorf("viewer delete: %d", r.code)
	}
	ke.mustJSON("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "Work"}, 201, nil)
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"color": "red"}); r.code != 400 {
		t.Errorf("no name: %d", r.code)
	}
	if r := a.do("PATCH", "/api/v1/categories/"+newID(), map[string]any{"name": "x"}); r.code != 404 {
		t.Errorf("unknown: %d", r.code)
	}
	if r := a.do("PATCH", "/api/v1/categories/"+c.ID, map[string]any{"bogus": 1}); r.code != 400 {
		t.Errorf("unknown field: %d", r.code)
	}
	var cats struct{ Categories []store.RCategory }
	a.mustJSON("GET", "/api/v1/lists/"+l.ID+"/categories", nil, 200, &cats)
	if len(cats.Categories) != 2 {
		t.Errorf("categories = %d", len(cats.Categories))
	}
	a.mustJSON("DELETE", "/api/v1/categories/"+c.ID, nil, 204, nil)
	if r := a.do("DELETE", "/api/v1/categories/"+c.ID, nil); r.code != 404 {
		t.Errorf("delete twice: %d", r.code)
	}
}

func TestKeysCanBeRenamedAndRotated(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	l := e.apiAs(sam, "write").newList("L")
	k := sam.mintLimited("old name", []string{l.ID}, "read")
	path := fmt.Sprintf("/api/v1/keys/%d", k.Item.ID)

	var item store.APIToken
	if r := sam.do("PATCH", path, map[string]any{"label": "  New name  "}); r.code != 200 {
		t.Fatalf("rename: %d %s", r.code, r.body)
	} else {
		r.json(t, &item)
	}
	if item.Label != "New name" {
		t.Errorf("label = %q", item.Label)
	}
	if r := sam.do("PATCH", path, map[string]any{"label": "  "}); r.code != 400 {
		t.Errorf("blank label: %d", r.code)
	}
	if r := sam.do("PATCH", path, map[string]any{"label": strings.Repeat("x", 500)}); r.code != 400 {
		t.Errorf("long label: %d", r.code)
	}
	if r := sam.do("PATCH", "/api/v1/keys/abc", map[string]any{"label": "x"}); r.code != 400 {
		t.Errorf("bad id: %d", r.code)
	}
	if r := sam.do("PATCH", "/api/v1/keys/999999999", map[string]any{"label": "x"}); r.code != 404 {
		t.Errorf("unknown: %d", r.code)
	}
	if r := sam.do("POST", "/api/v1/keys/abc/rotate", nil); r.code != 400 {
		t.Errorf("rotate bad id: %d", r.code)
	}
	if r := sam.do("POST", "/api/v1/keys/999999999/rotate", nil); r.code != 404 {
		t.Errorf("rotate unknown: %d", r.code)
	}

	// use it, then rotate it
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("before: %d", r.code)
	}
	var rot keyOut
	if r := sam.do("POST", path+"/rotate", nil); r.code != 200 {
		t.Fatalf("rotate: %d %s", r.code, r.body)
	} else {
		r.json(t, &rot)
	}
	if rot.Token == "" || rot.Token == k.Token || rot.Item.ID != k.Item.ID {
		t.Fatalf("rotate gave %+v", rot)
	}
	if rot.Item.Label != "New name" || len(rot.Item.Lists) != 1 || rot.Item.Lists[0] != l.ID || rot.Item.Prefix == k.Item.Prefix {
		t.Errorf("rotated item = %+v", rot.Item)
	}
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 401 {
		t.Errorf("the old secret still works: %d", r.code)
	}
	if r := e.bearer(rot.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Errorf("the new secret: %d", r.code)
	}
	// someone else's key
	kim := e.signIn("kim")
	if r := kim.do("PATCH", path, map[string]any{"label": "mine now"}); r.code != 404 {
		t.Errorf("renaming someone's key: %d", r.code)
	}
	if r := kim.do("POST", path+"/rotate", nil); r.code != 404 {
		t.Errorf("rotating someone's key: %d", r.code)
	}
	// a key itself cannot manage keys
	if r := e.bearer(rot.Token, "POST", path+"/rotate", nil); r.code != 401 && r.code != 403 {
		t.Errorf("a key rotated itself: %d", r.code)
	}
	// and the audit trail records both
	var ev struct{ Events []store.KeyEvent }
	if r := sam.do("GET", "/api/v1/keys/events", nil); r.code != 200 {
		t.Fatalf("events: %d", r.code)
	} else {
		r.json(t, &ev)
	}
	kinds := map[string]bool{}
	for _, x := range ev.Events {
		kinds[x.Event] = true
	}
	if !kinds["renamed"] || !kinds["rotated"] {
		t.Errorf("events = %v", kinds)
	}
}

// If writing a key's history fails, the rename or replacement must not half happen: the key keeps its name and secret.
func TestRenamingOrRotatingAKeyIsAllOrNothing(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	k := sam.mintKey("original", "read")
	path := fmt.Sprintf("/api/v1/keys/%d", k.Item.ID)
	if _, err := rawDB.Exec(`ALTER TABLE api_key_events RENAME TO api_key_events_off`); err != nil {
		t.Fatal(err)
	}
	restored := false
	restore := func() {
		if !restored {
			restored = true
			rawDB.Exec(`ALTER TABLE IF EXISTS api_key_events_off RENAME TO api_key_events`)
		}
	}
	t.Cleanup(restore)
	if r := sam.do("PATCH", path, map[string]any{"label": "renamed"}); r.code != 500 {
		t.Errorf("rename with no history table: %d", r.code)
	}
	if r := sam.do("POST", path+"/rotate", nil); r.code != 500 {
		t.Errorf("rotate with no history table: %d", r.code)
	}
	restore()
	var ks struct{ Tokens []store.APIToken }
	sam.mustJSONGet(t, "/api/v1/keys", &ks)
	if len(ks.Tokens) != 1 || ks.Tokens[0].Label != "original" {
		t.Errorf("the rename half happened: %+v", ks.Tokens)
	}
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Errorf("the old secret stopped working although the rotation failed: %d", r.code)
	}
}

func (p *person) mustJSONGet(t *testing.T, path string, v any) {
	t.Helper()
	r := p.do("GET", path, nil)
	if r.code != 200 {
		t.Fatalf("GET %s: %d %s", path, r.code, r.body)
	}
	r.json(t, v)
}

func TestV1RestoringWhatWasEmptiedFromTheTrash(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("L")
	tk := a.newTask(l.ID, map[string]any{"title": "old"})
	kid := a.newTask(l.ID, map[string]any{"title": "kept"})
	gone := a.newList("Old list")
	a.mustJSON("DELETE", "/api/v1/tasks/"+tk.ID, nil, 204, nil)
	a.mustJSON("DELETE", "/api/v1/lists/"+gone.ID, nil, 204, nil)
	// a list that is not deleted is returned as it is
	a.mustJSON("POST", "/api/v1/lists/"+l.ID+"/restore", nil, 200, nil)
	// after the Trash is emptied, nothing comes back
	now := time.Now().Add((store.TrashDays + 1) * 24 * time.Hour)
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now) })
	if n, err := testStore.PurgeTrash(context.Background()); err != nil || n < 2 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if r := a.do("POST", "/api/v1/tasks/"+tk.ID+"/restore", nil); r.code != 404 {
		t.Errorf("an emptied task: %d %s", r.code, r.body)
	}
	if r := a.do("POST", "/api/v1/lists/"+gone.ID+"/restore", nil); r.code != 404 {
		t.Errorf("an emptied list: %d %s", r.code, r.body)
	}
	var tr store.Trash
	a.mustJSON("GET", "/api/v1/trash", nil, 200, &tr)
	if len(tr.Tasks) != 0 || len(tr.Lists) != 0 {
		t.Errorf("the Trash still lists %d tasks and %d lists", len(tr.Tasks), len(tr.Lists))
	}
	_ = kid
}

func TestV1ASubtaskDeletedOnItsOwnIsNotRestoredWithItsParent(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("L")
	parent := a.newTask(l.ID, map[string]any{"title": "parent"})
	var kid store.RTask
	a.mustJSON("POST", "/api/v1/tasks/"+parent.ID+"/subtasks", map[string]any{"title": "kid"}, 201, &kid)
	a.mustJSON("DELETE", "/api/v1/tasks/"+kid.ID, nil, 204, nil)
	a.mustJSON("DELETE", "/api/v1/tasks/"+parent.ID, nil, 204, nil)
	a.mustJSON("POST", "/api/v1/tasks/"+parent.ID+"/restore", nil, 200, nil)
	if r := a.do("GET", "/api/v1/tasks/"+kid.ID, nil); r.code != 404 {
		t.Errorf("the subtask deleted earlier came back with its parent: %d", r.code)
	}
	a.mustJSON("POST", "/api/v1/tasks/"+kid.ID+"/restore", nil, 200, nil)
	a.mustJSON("GET", "/api/v1/tasks/"+kid.ID, nil, 200, nil)
}

func TestV1NewRoutesRefuseBadInput(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	a := e.apiAs(sam, "write")
	l := a.newList("L")
	for _, c := range []struct {
		m, p string
		b    any
	}{
		{"POST", "/api/v1/lists/" + l.ID + "/categories", map[string]any{"name": "x", "bogus": 1}},
		{"POST", "/api/v1/lists/" + l.ID + "/categories", map[string]any{"name": "x", "id": "not-an-id"}},
		{"POST", "/api/v1/lists/" + l.ID + "/categories", map[string]any{"name": "x", "color": "chartreuse"}},
		{"PATCH", "/api/v1/categories/" + newID(), map[string]any{"color": "chartreuse"}},
	} {
		if r := a.do(c.m, c.p, c.b); r.code != 400 && r.code != 404 {
			t.Errorf("%s %s %v: %d %s", c.m, c.p, c.b, r.code, r.body)
		}
	}
	if r := a.do("POST", "/api/v1/lists/"+l.ID+"/categories", map[string]any{"name": "x"}, "Idempotency-Key", strings.Repeat("k", 200)); r.code != 400 {
		t.Errorf("a very long Idempotency-Key: %d", r.code)
	}
	for _, body := range []string{"not json", `{"label": 5}`, `{"label":"x","extra":1}`} {
		r := e.raw(sam.token, "PATCH", "/api/v1/keys/1", body)
		if r.code != 400 {
			t.Errorf("rename with %q: %d", body, r.code)
		}
	}
	if r := a.do("GET", "/api/v1/tasks?done=maybe", nil); r.code != 400 {
		t.Errorf("a bad filter: %d", r.code)
	}
	if r := a.do("GET", "/api/v1/lists/"+newID()+"/members", nil); r.code != 404 {
		t.Errorf("members of an unknown list: %d", r.code)
	}
}

func TestTheReleaseNotesAreForSignedInPeopleOnly(t *testing.T) {
	e := newEnv(t)
	e.srv.SetChangelog("## [9.9.9] — 2026-01-01\n\n- A note.\n")
	if r := e.raw("", "GET", "/api/changelog", nil); r.code != 401 {
		t.Errorf("signed out: %d", r.code)
	}
	var got struct{ Markdown string }
	e.signIn("sam").do("GET", "/api/changelog", nil).json(t, &got)
	if !strings.Contains(got.Markdown, "[9.9.9]") {
		t.Errorf("markdown = %q", got.Markdown)
	}
}
