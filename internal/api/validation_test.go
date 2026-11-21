package api

import (
	"net/http"
	"strings"
	"testing"

	"todone-web-api/internal/auth"
)

// Malformed, hostile and half-configured requests: each must be refused with the right 4xx and a plain
// JSON error - never a 500, never a silent success.
func TestRequestsThatAreWrongAreRefusedWithTheRightStatus(t *testing.T) {
	e := newEnv(t)
	sam := e.signInAdmin("sam")
	list := sam.newList("Groceries")

	manyCursors := map[string]int64{}
	for i := 0; i <= maxCursors; i++ {
		manyCursors[newID()] = 1
	}

	for _, c := range []struct {
		name         string
		method, path string
		body         any
		want         int
	}{
		{"a misspelt field on capture", "POST", "/api/capture", map[string]any{"urll": "https://example.com"}, 400},
		{"a misspelt field on say", "POST", "/api/capture/say", map[string]any{"txt": "milk"}, 400},
		{"a misspelt field on token creation", "POST", "/api/tokens", map[string]any{"lable": "x"}, 400},
		{"too many pull cursors", "POST", "/api/sync/pull", map[string]any{"cursors": manyCursors}, 400},
		{"deleting a token with a bad id", "DELETE", "/api/tokens/abc", nil, 400},
		{"dismissing a conflict with a bad id", "POST", "/api/conflicts/abc/dismiss", map[string]any{}, 400},
		{"revoking a user with a bad id", "POST", "/api/admin/users/nope/revoke", map[string]any{}, 400},
		{"unsubscribing with no endpoint", "POST", "/api/push/unsubscribe", map[string]any{"endpoint": ""}, 400},
		{"snoozing with a bad reminder id", "POST", "/api/reminders/nope/snooze", map[string]any{}, 400},
		{"snoozing for a negative time", "POST", "/api/reminders/" + newID() + "/snooze", map[string]any{"minutes": -5}, 400},
		{"snoozing for more than a day", "POST", "/api/reminders/" + newID() + "/snooze", map[string]any{"minutes": 5000}, 400},
		{"finishing with a bad reminder id", "POST", "/api/reminders/nope/done", map[string]any{}, 400},
		{"sharing with an invalid role", "PUT", "/api/lists/" + list + "/members/kim", map[string]any{"role": "owner"}, 400},
		{"sharing with someone who never signed in", "PUT", "/api/lists/" + list + "/members/ghost", map[string]any{"role": "editor"}, 404},
		{"sharing with yourself", "PUT", "/api/lists/" + list + "/members/sam", map[string]any{"role": "editor"}, 400},
		{"undoing a sentence with a bad id", "POST", "/api/capture/say/nope/undo", map[string]any{}, 400},
		// Push is not configured on this server: say so, rather than pretend.
		{"subscribing when push is not set up", "POST", "/api/push/subscribe", goodSub("fcm.googleapis.com"), 503},
		{"testing push when it is not set up", "POST", "/api/push/test", map[string]any{}, 503},
	} {
		res := sam.do(c.method, c.path, c.body)
		if res.code != c.want {
			t.Errorf("%s: %s %s -> %d %s, want %d", c.name, c.method, c.path, res.code, strings.TrimSpace(string(res.body)), c.want)
		}
		if ct := res.h.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s: content-type %q, want JSON", c.name, ct)
		}
	}
}

func TestPushTestCountsADeviceThatCannotBeReached(t *testing.T) {
	e, spy := pushEnv(t)
	sam := e.signIn("sam")
	sam.do("POST", "/api/push/subscribe", goodSub("fcm.googleapis.com"))
	spy.state = 500 // the push service is down: not a gone device, so it is kept and counted as failed
	var out map[string]int
	sam.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 1 || out["failed"] != 1 || out["sent"] != 0 {
		t.Fatalf("%v", out)
	}
	spy.state = 0
	sam.do("POST", "/api/push/test", map[string]any{}).json(t, &out)
	if out["devices"] != 1 || out["sent"] != 1 {
		t.Fatalf("a device that had a bad moment was dropped: %v", out)
	}
}

func TestTheEndpointPolicyCanBeReplacedAndABadBaseURLIsRefused(t *testing.T) {
	e, _ := pushEnv(t)
	sam := e.signIn("sam")
	local := goodSub("127.0.0.1:9")
	if res := sam.do("POST", "/api/push/subscribe", local); res.code != http.StatusBadRequest {
		t.Fatalf("a local address was accepted by the default policy: %d", res.code)
	}
	e.srv.SetEndpointPolicy(func(string) bool { return true })
	if res := sam.do("POST", "/api/push/subscribe", local); res.code != http.StatusNoContent && res.code != http.StatusOK && res.code != http.StatusCreated {
		t.Fatalf("the replacement policy was ignored: %d %s", res.code, res.body)
	}
	// Setting a policy before push is configured is harmless.
	bare := newEnv(t)
	bare.srv.SetEndpointPolicy(func(string) bool { return true })

	a, err := auth.New(auth.Config{Issuer: "http://x", ClientID: "c", ClientSecret: "s", BaseURL: bare.base}, testStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(testStore, a, "not a url"); err == nil {
		t.Error("New accepted a base URL that is not an absolute address")
	}
}
