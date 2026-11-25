package api

import (
	"testing"
	"testing/fstest"

	"todone-web-api/internal/version"
)

// Every API reply says which release and build answered, so a page that is not the same build can say so at once.

func builtApp(build string) fstest.MapFS {
	fsys := fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}
	if build != "" {
		fsys["build.json"] = &fstest.MapFile{Data: []byte(`{"build":"` + build + `"}`)}
	}
	return fsys
}

func TestEveryAPIReplyCarriesTheReleaseAndTheBuild(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-abc123"))
	sam := e.signIn("sam")
	for name, r := range map[string]resp{
		"a normal reply":      sam.do("GET", "/api/me", nil),
		"the version route":   sam.do("GET", "/api/version", nil),
		"a refusal":           sam.do("GET", "/api/nonexistent", nil),
		"not signed in":       e.raw("", "GET", "/api/me", nil),
		"a bad request":       sam.do("POST", "/api/sync/push", map[string]any{"nope": 1}),
		"the sync route":      sam.do("POST", "/api/sync/pull", map[string]any{"cursors": map[string]int{}}),
		"the member listing":  sam.do("GET", "/api/lists/"+newID()+"/members", nil),
		"a missing list":      sam.do("PUT", "/api/lists/"+newID()+"/members/kim", map[string]string{"role": "viewer"}),
		"the live event link": sam.do("OPTIONS", "/api/events", nil),
	} {
		if got := r.h.Get("X-ToDone-Build"); got != "1.9.0-abc123" {
			t.Errorf("%s (%d): build header %q", name, r.code, got)
		}
		if got := r.h.Get("X-ToDone-Version"); got != version.Version {
			t.Errorf("%s (%d): version header %q, want %q", name, r.code, got, version.Version)
		}
	}
}

func TestNoBuildIsReportedWhenThereIsNoBuiltAppToCompareWith(t *testing.T) {
	e := newEnv(t) // no app built in (a fresh clone, or a test server without one)
	sam := e.signIn("sam")
	r := sam.do("GET", "/api/me", nil)
	if r.h.Get("X-ToDone-Build") != "" {
		t.Errorf("a build was reported with no app to identify: %q", r.h.Get("X-ToDone-Build"))
	}
	if r.h.Get("X-ToDone-Version") != version.Version {
		t.Errorf("the release is still reported: %q", r.h.Get("X-ToDone-Version"))
	}
	// An app without its build file (built by an older build script) says nothing either, rather than guessing.
	e.srv.SetApp(builtApp(""))
	if got := sam.do("GET", "/api/me", nil).h.Get("X-ToDone-Build"); got != "" {
		t.Errorf("an app with no build.json reported %q", got)
	}
}

func TestAnUnreadableBuildFileIsIgnoredNotTrusted(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for name, data := range map[string]string{
		"not json":    "banana",
		"wrong shape": `["x"]`,
		"too long":    `{"build":"` + string(make([]byte, 200)) + `"}`,
		"empty":       `{"build":""}`,
	} {
		e.srv.SetApp(fstest.MapFS{"index.html": {Data: []byte("x")}, "build.json": {Data: []byte(data)}})
		if got := sam.do("GET", "/api/me", nil).h.Get("X-ToDone-Build"); got != "" {
			t.Errorf("%s: reported %q", name, got)
		}
	}
}

func TestTheReportedBuildCanBeChangedWhileRunning(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-one"))
	sam := e.signIn("sam")
	if got := sam.do("GET", "/api/me", nil).h.Get("X-ToDone-Build"); got != "1.9.0-one" {
		t.Fatalf("first: %q", got)
	}
	e.srv.SetBuild("1.9.0-two")
	if got := sam.do("GET", "/api/me", nil).h.Get("X-ToDone-Build"); got != "1.9.0-two" {
		t.Fatalf("after the change: %q", got)
	}
}

func TestPagesThatAreNotTheAPIDoNotCarryIt(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-abc123"))
	r := e.raw("", "GET", "/healthz", nil)
	if r.h.Get("X-ToDone-Build") != "" {
		t.Errorf("/healthz carried the build header")
	}
}

// ---- a page that says it is a different build may look but not write ----

func TestAPageOfAnotherBuildCannotWriteButCanStillLook(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-new"))
	sam := e.signIn("sam")
	list := sam.newList("Chores")
	stale := "X-ToDone-Client-Build"

	// writes of every kind are refused, and nothing is applied
	task := newID()
	push := sam.do("POST", "/api/sync/push", map[string]any{"changes": []any{sam.change("task", task, "list_id", list, "parent_id", nil, "title", "Sneaky", "position", "V")}}, stale, "1.9.0-old")
	if push.code != 426 {
		t.Fatalf("a push from an old page: %d %s", push.code, push.body)
	}
	if got := sam.titlesInOrder(list); len(got) != 0 {
		t.Fatalf("the refused push was applied: %v", got)
	}
	kim := e.signIn("kim")
	for name, r := range map[string]resp{
		"sharing": sam.do("PUT", "/api/lists/"+list+"/members/"+kim.user.Username, map[string]string{"role": "viewer"}, stale, "1.9.0-old"),
		"leaving": sam.do("DELETE", "/api/lists/"+list+"/members/"+kim.user.ID, nil, stale, "1.9.0-old"),
	} {
		if r.code != 426 {
			t.Errorf("%s from an old page: %d", name, r.code)
		}
	}
	// the refusal says which build answered, so the page can tell the person why
	if push.h.Get("X-ToDone-Build") != "1.9.0-new" {
		t.Errorf("the refusal did not name the server's build: %q", push.h.Get("X-ToDone-Build"))
	}
	// Reading by GET is still allowed, so the page can learn why. Syncing (a POST) is not: a page that is not this build
	// has stopped syncing, and should not take in data it may misread.
	if r := sam.do("POST", "/api/sync/pull", map[string]any{"cursors": map[string]int{}}, stale, "1.9.0-old"); r.code != 426 {
		t.Errorf("a sync pull from an old page: %d", r.code)
	}
	if r := sam.do("GET", "/api/me", nil, stale, "1.9.0-old"); r.code != 200 {
		t.Errorf("/api/me from an old page: %d", r.code)
	}
}

func TestAPageOfTheSameBuildWritesNormally(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-new"))
	sam := e.signIn("sam")
	list := sam.newList("Chores")
	task := newID()
	r := sam.do("POST", "/api/sync/push", map[string]any{"changes": []any{sam.change("task", task, "list_id", list, "parent_id", nil, "title", "Fine", "position", "V")}}, "X-ToDone-Client-Build", "1.9.0-new")
	if r.code != 200 {
		t.Fatalf("a push from a page of the same build: %d %s", r.code, r.body)
	}
	if got := sam.titlesInOrder(list); len(got) != 1 {
		t.Fatalf("the push was not applied: %v", got)
	}
}

func TestPagesThatDoNotSayWhichBuildTheyAreAreNotAffected(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(builtApp("1.9.0-new"))
	sam := e.signIn("sam")
	list := sam.newList("Chores") // newList and addTask send no build header, as the older apps and the extension do
	if sam.addTask(list, "From an app that does not say") == "" {
		t.Fatal("a write with no build header was refused")
	}
}

func TestNothingIsRefusedWhenTheServerDoesNotKnowItsOwnBuild(t *testing.T) {
	e := newEnv(t) // no app built in, so no build to compare with
	sam := e.signIn("sam")
	list := sam.newList("Chores")
	task := newID()
	r := sam.do("POST", "/api/sync/push", map[string]any{"changes": []any{sam.change("task", task, "list_id", list, "parent_id", nil, "title", "Fine", "position", "V")}}, "X-ToDone-Client-Build", "anything-at-all")
	if r.code != 200 {
		t.Fatalf("with no known build to compare, a write was refused: %d", r.code)
	}
}
