package api

import "testing"

func TestAnAdminRestoringSomeoneNeedsARealId(t *testing.T) {
	e := newEnv(t)
	sam := e.signInAdmin("sam")
	if r := sam.do("POST", "/api/admin/users/not-an-id/restore", nil); r.code != 400 {
		t.Fatalf("got %d", r.code)
	}
}

func TestPushRoutesRefuseBodiesThatAreNotJSON(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for _, path := range []string{"/api/push/subscribe", "/api/push/unsubscribe"} {
		if r := sam.do("POST", path, "{not json"); r.code != 400 && r.code != 503 {
			t.Fatalf("%s: %d %s", path, r.code, r.body)
		}
	}
}

func TestTheExtensionDownloadIsNotFoundWhenTheAppHasNoExtension(t *testing.T) {
	e := appEnv(t)
	sam := e.signIn("sam")
	if r := sam.do("GET", "/extension.zip", nil); r.code != 404 {
		t.Fatalf("got %d", r.code)
	}
}

func TestAFileTheAppDoesNotHaveIsNotFound(t *testing.T) {
	e := appEnv(t)
	if r := e.raw("", "GET", "/assets/nothing-here.js", nil); r.code != 404 {
		t.Fatalf("got %d", r.code)
	}
}

func TestSharingNeedsAReadableBody(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	list := sam.newList("Chores")
	if r := sam.do("PUT", "/api/lists/"+list+"/members/kim", "{not json"); r.code != 400 {
		t.Fatalf("got %d", r.code)
	}
}
