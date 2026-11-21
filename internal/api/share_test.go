package api

import (
	"strings"
	"testing"
)

type shareReply struct {
	ListID string `json:"listId"`
	Ask    bool   `json:"ask"`
}
type targetsReply struct {
	Lists       []struct{ ID, Name string } `json:"lists"`
	DefaultList string                      `json:"defaultList"`
	Ask         bool                        `json:"ask"`
}

func TestWhereSharedThingsGoIsChosenInTheAppAndReadByTheExtension(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	reading, other := sam.newList("Reading"), sam.newList("Other")

	var got shareReply
	sam.do("GET", "/api/settings/share", nil).json(t, &got)
	if got != (shareReply{}) {
		t.Fatalf("a new person: %+v", got)
	}
	if res := sam.do("PUT", "/api/settings/share", map[string]any{"listId": reading, "ask": false}); res.code != 200 {
		t.Fatalf("%d %s", res.code, res.body)
	}
	sam.do("GET", "/api/settings/share", nil).json(t, &got)
	if got.ListID != reading || got.Ask {
		t.Fatalf("%+v", got)
	}

	// The browser extension only has a connection code. It can read the choice with the list of places to save to.
	tok := sam.mintToken("extension")
	var targets targetsReply
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &targets)
	if targets.DefaultList != reading || targets.Ask || len(targets.Lists) != 2 {
		t.Fatalf("%+v", targets)
	}
	// ...but cannot change it: the code works on the capture routes only.
	if res := e.bearer(tok, "PUT", "/api/settings/share", map[string]any{"listId": other}); res.code != 401 && res.code != 403 {
		t.Fatalf("a connection code changed the setting: %d", res.code)
	}
	if res := e.bearer(tok, "GET", "/api/settings/share", nil); res.code != 401 {
		t.Fatalf("a connection code read it from the settings route: %d", res.code)
	}

	sam.do("PUT", "/api/settings/share", map[string]any{"listId": other, "ask": true})
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &targets)
	if targets.DefaultList != other || !targets.Ask {
		t.Fatalf("after the change: %+v", targets)
	}
}

func TestSharedThingsCannotBeSentToAListThePersonCannotAddTo(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	samList := sam.newList("Sam's")
	shared := sam.newList("Shared")
	sam.share(shared, kim, "viewer")

	for name, c := range map[string]struct {
		body map[string]any
		want string
	}{
		"someone else's list":        {map[string]any{"listId": samList}, "choose a list you can add to"},
		"a list shared view-only":    {map[string]any{"listId": shared}, "choose a list you can add to"},
		"a list that does not exist": {map[string]any{"listId": newID()}, "choose a list you can add to"},
		"not an id":                  {map[string]any{"listId": "banana"}, "bad list id"},
		"a misspelt field":           {map[string]any{"list": samList}, "invalid JSON"},
	} {
		res := kim.do("PUT", "/api/settings/share", c.body)
		if res.code != 400 || !strings.Contains(string(res.body), c.want) {
			t.Errorf("%s: %d %s, want 400 containing %q", name, res.code, res.body, c.want)
		}
	}
	var got shareReply
	kim.do("GET", "/api/settings/share", nil).json(t, &got)
	if got != (shareReply{}) {
		t.Errorf("a refused choice was kept: %+v", got)
	}
}

func TestADefaultThePersonHasLostIsNotOfferedToTheExtension(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	list := sam.newList("Shared")
	sam.share(list, kim, "editor")
	kim.do("PUT", "/api/settings/share", map[string]any{"listId": list})
	tok := kim.mintToken("ext")

	var targets targetsReply
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &targets)
	if targets.DefaultList != list {
		t.Fatalf("%+v", targets)
	}
	sam.share(list, kim, "viewer") // demoted: can no longer add to it
	e.bearer(tok, "GET", "/api/capture/targets", nil).json(t, &targets)
	if targets.DefaultList != "" {
		t.Fatalf("a list the person can no longer add to is still offered as the default: %+v", targets)
	}
}

func TestTheShareSettingsRoutesNeedASession(t *testing.T) {
	e := newEnv(t)
	for _, m := range []string{"GET", "PUT"} {
		if res := e.raw("", m, "/api/settings/share", map[string]any{}); res.code != 401 {
			t.Errorf("%s without a session: %d", m, res.code)
		}
	}
}
