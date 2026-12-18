package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"todone-web-api/internal/store"
)

// The audit trail of API keys: where each was last used, and a history a person can read of when each was made,
// first used and deleted.

type keyEventsReply struct {
	Events []store.KeyEvent `json:"events"`
}

func (p *person) keyEvents() []store.KeyEvent {
	p.e.t.Helper()
	r := p.do("GET", "/api/v1/keys/events", nil)
	checkReply(p.e.t, "GET", "/api/v1/keys/events", r)
	if r.code != 200 {
		p.e.t.Fatalf("key events: %d %s", r.code, r.body)
	}
	var out keyEventsReply
	r.json(p.e.t, &out)
	return out.Events
}

func kinds(evs []store.KeyEvent) string {
	var k []string
	for _, e := range evs {
		k = append(k, e.Event)
	}
	return strings.Join(k, ",")
}

func TestKeyHistoryTellsTheLifeOfAKey(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	k := sam.mintKey("Nightly backup", "read")
	evs := sam.keyEvents()
	if kinds(evs) != "created" || evs[0].KeyLabel != "Nightly backup" || evs[0].KeyID != k.Item.ID || evs[0].KeyPrefix != k.Item.Prefix || fmt.Sprint(evs[0].Scopes) != "[read]" {
		t.Fatalf("after making a key: %+v", evs)
	}
	if evs[0].From == "" {
		t.Error("the event does not say where the request came from")
	}

	// the first use is written once, with where and what it came from; later uses are not
	for i := 0; i < 3; i++ {
		r := e.raw("", "GET", "/api/v1/me", nil, "Authorization", "Bearer "+k.Token, "X-Forwarded-For", "203.0.113.7", "User-Agent", "backup-cron/1.2")
		if r.code != 200 {
			t.Fatalf("use: %d", r.code)
		}
	}
	evs = sam.keyEvents()
	if kinds(evs) != "first_used,created" {
		t.Fatalf("after use: %s", kinds(evs))
	}
	if evs[0].From != "203.0.113.7" || evs[0].Agent != "backup-cron/1.2" {
		t.Errorf("first use came from %q with %q", evs[0].From, evs[0].Agent)
	}
	var list struct{ Tokens []store.APIToken }
	sam.doJSON(t, "GET", "/api/v1/keys", &list)
	if list.Tokens[0].LastUsedFrom != "203.0.113.7" || list.Tokens[0].LastUsedAgent != "backup-cron/1.2" {
		t.Errorf("the list does not say where it was last used: %+v", list.Tokens[0])
	}

	// the key moves to another address: the list follows at once, and it is not a second "first use"
	e.raw("", "GET", "/api/v1/me", nil, "Authorization", "Bearer "+k.Token, "X-Forwarded-For", "198.51.100.9", "User-Agent", "backup-cron/1.2")
	sam.doJSON(t, "GET", "/api/v1/keys", &list)
	if list.Tokens[0].LastUsedFrom != "198.51.100.9" {
		t.Errorf("last used from %q, want 198.51.100.9", list.Tokens[0].LastUsedFrom)
	}
	if kinds(sam.keyEvents()) != "first_used,created" {
		t.Errorf("a move made events: %s", kinds(sam.keyEvents()))
	}

	// deleting is written down, with what the key was
	if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", k.Item.ID), nil, "X-Forwarded-For", "192.0.2.1"); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	evs = sam.keyEvents()
	if kinds(evs) != "deleted,first_used,created" || evs[0].KeyLabel != "Nightly backup" || evs[0].From != "192.0.2.1" {
		t.Errorf("after delete: %+v", evs)
	}
	// deleting a key that is not there writes nothing
	if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", k.Item.ID), nil); r.code != 404 {
		t.Errorf("again: %d", r.code)
	}
	if len(sam.keyEvents()) != 3 {
		t.Errorf("a failed delete wrote an event")
	}
}

func TestKeyHistoryIsPrivateAndForTheBrowserOnly(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	k := sam.mintKey("sam's", "write")
	kim.mintKey("kim's", "read")
	for _, ev := range kim.keyEvents() {
		if ev.KeyLabel == "sam's" {
			t.Fatalf("kim reads sam's history: %+v", ev)
		}
	}
	if r := e.raw("", "GET", "/api/v1/keys/events", nil, "Authorization", "Bearer "+k.Token); r.code != 401 {
		t.Errorf("a key reads the key history: %d", r.code)
	}
	if r := e.raw("", "GET", "/api/v1/keys/events", nil); r.code != 401 {
		t.Errorf("nobody reads the key history: %d", r.code)
	}
}

func TestKeyHistoryNeverHoldsSecretsOrBendableText(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	k := sam.mintKey("k", "read")
	long := strings.Repeat("x", 500)
	e.raw("", "GET", "/api/v1/me", nil, "Authorization", "Bearer "+k.Token, "X-Forwarded-For", "203.0.113.7\u202e", "User-Agent", "evil\u200bagent"+long)
	evs := sam.keyEvents()
	first := evs[0]
	if strings.ContainsAny(first.From+first.Agent, "\u202e\u200b") {
		t.Errorf("invisible or direction-changing characters were kept: %q %q", first.From, first.Agent)
	}
	if len([]rune(first.Agent)) > 200 {
		t.Errorf("a %d-character agent was kept", len([]rune(first.Agent)))
	}
	r := sam.do("GET", "/api/v1/keys/events", nil)
	if strings.Contains(string(r.body), k.Token) || strings.Contains(string(r.body), "token_hash") {
		t.Error("the history holds the secret")
	}
}

func TestKeyHistoryKeepsTheNewestTwoHundred(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for i := 0; i < store.KeyEventsKept/2+10; i++ { // each make and delete is two events
		k := sam.mintKey(fmt.Sprintf("k%d", i), "read")
		if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", k.Item.ID), nil); r.code != 204 {
			t.Fatalf("delete: %d", r.code)
		}
	}
	evs, err := testStore.KeyEvents(context.Background(), sam.user.ID, store.KeyEventsKept)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != store.KeyEventsKept {
		t.Fatalf("kept %d events, want %d", len(evs), store.KeyEventsKept)
	}
	if evs[0].KeyLabel != fmt.Sprintf("k%d", store.KeyEventsKept/2+9) || evs[0].Event != "deleted" {
		t.Errorf("the newest is %+v", evs[0])
	}
	if len(sam.keyEvents()) != 100 {
		t.Errorf("the page is not capped at 100")
	}
}

func TestKeyHistoryRecordsAnAdministratorEndingKeys(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	sam.mintKey("one", "read")
	sam.mintKey("two", "write")
	ctx := store.WithSource(context.Background(), "192.0.2.50", "admin-browser")
	if err := testStore.RevokeUser(ctx, sam.user.ID); err != nil {
		t.Fatal(err)
	}
	evs, err := testStore.KeyEvents(context.Background(), sam.user.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var ended []string
	for _, ev := range evs {
		if ev.Event == "revoked_by_admin" {
			ended = append(ended, ev.KeyLabel)
			if ev.From != "192.0.2.50" {
				t.Errorf("ended from %q", ev.From)
			}
		}
	}
	if len(ended) != 2 {
		t.Errorf("an administrator ending two keys wrote %v", ended)
	}
}

func (p *person) doJSON(t *testing.T, method, path string, v any) {
	t.Helper()
	r := p.do(method, path, nil)
	checkReply(t, method, path, r)
	if r.code != 200 {
		t.Fatalf("%s %s: %d %s", method, path, r.code, r.body)
	}
	r.json(t, v)
}
