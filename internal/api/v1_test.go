package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

// The public API, /api/v1. Layers 1, 2, 4 and 6 of docs/plan: the spec and the router agree, the credentials matrix,
// one error shape, and the lifecycle of keys.

type keyOut struct {
	Token string         `json:"token"`
	Item  store.APIToken `json:"item"`
}

// mintKey makes an API key through the public route, as the app does.
func (p *person) mintKey(label string, scopes ...string) keyOut {
	p.e.t.Helper()
	r := p.do("POST", "/api/v1/keys", map[string]any{"label": label, "scopes": scopes})
	if r.code != 201 {
		p.e.t.Fatalf("mint key: %d %s", r.code, r.body)
	}
	var out keyOut
	r.json(p.e.t, &out)
	return out
}

func samplePath(p string) string {
	p = strings.ReplaceAll(p, "{id}", "1")
	return p
}

// assertEnvelope checks a reply is the one error shape of the public API.
func assertEnvelope(t *testing.T, what string, r resp, wantCode string) {
	t.Helper()
	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.body, &out); err != nil || out.Error.Code == "" || out.Error.Message == "" {
		t.Errorf("%s: not the error shape: %d %q", what, r.code, r.body)
		return
	}
	if wantCode != "" && out.Error.Code != wantCode {
		t.Errorf("%s: code %q, want %q", what, out.Error.Code, wantCode)
	}
	if ct := r.h.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("%s: content type %q", what, ct)
	}
}

// Layer 1: every route is in the spec and every operation in the spec is a route, with the same access.
func TestV1SpecAndRoutesAgree(t *testing.T) {
	e := newEnv(t)
	var spec struct {
		Paths map[string]map[string]struct {
			Access    string                    `json:"x-access"`
			Responses map[string]map[string]any `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(openAPIV1, &spec); err != nil {
		t.Fatal(err)
	}
	inSpec := map[string]string{}
	for path, ops := range spec.Paths {
		for method, op := range ops {
			key := strings.ToUpper(method) + " " + path
			inSpec[key] = op.Access
			if path != "/api/v1/openapi.json" {
				if _, ok := op.Responses["401"]; !ok {
					t.Errorf("%s does not document its 401", key)
				}
			}
		}
	}
	routes := map[string]string{}
	for _, r := range e.srv.v1Routes() {
		key := r.Method + " " + r.Path
		if _, dup := routes[key]; dup {
			t.Errorf("%s is listed twice", key)
		}
		routes[key] = r.Need
	}
	for k, need := range routes {
		access, ok := inSpec[k]
		if !ok {
			t.Errorf("%s is a route but is not in openapi/v1.json", k)
			continue
		}
		want := need
		if need == needAnyKey || need == needPublic {
			want = ""
		}
		if access != want {
			t.Errorf("%s: spec says access %q, the route needs %q", k, access, want)
		}
	}
	for k := range inSpec {
		if _, ok := routes[k]; !ok {
			t.Errorf("%s is in openapi/v1.json but is not a route", k)
		}
	}
	// and the served file is the same file
	r := e.raw("", "GET", "/api/v1/openapi.json", nil)
	if r.code != 200 || string(r.body) != string(openAPIV1) {
		t.Errorf("the served spec: %d", r.code)
	}
}

// Layer 2: for every route, who gets in and who does not.
func TestV1CredentialsMatrix(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	keys := map[string]string{
		"capture": sam.mintKey("c", "capture").Token,
		"read":    sam.mintKey("r", "read").Token,
		"write":   sam.mintKey("w", "write").Token,
	}
	revoked := sam.mintKey("gone", "write")
	if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", revoked.Item.ID), nil); r.code != 204 {
		t.Fatalf("revoke: %d", r.code)
	}
	blocked := kim.mintKey("kim", "write").Token
	admin := e.signInAdmin("root")
	if r := admin.do("POST", "/api/admin/users/"+kim.user.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("block: %d", r.code)
	}

	for _, rt := range e.srv.v1Routes() {
		name := rt.Method + " " + rt.Path
		path := samplePath(rt.Path)
		if rt.Need == needPublic {
			if r := e.raw("", rt.Method, path, nil); r.code != 200 {
				t.Errorf("%s with no credentials: %d, want 200", name, r.code)
			}
			continue
		}
		// nobody, a junk key, a key of the wrong shape, a key that was revoked, a blocked person's key
		for what, tok := range map[string]string{"no credentials": "", "junk key": "tdn_nope", "wrong shape": "abc", "revoked key": revoked.Token, "blocked person's key": blocked} {
			var r resp
			if tok == "" {
				r = e.raw("", rt.Method, path, nil)
			} else if rt.Need == needCookie {
				// the routes only a signed-in browser may use: a script sends no Origin, and a page's request is
				// refused as cross-site before it is even asked who it is (see the security tests)
				r = e.raw("", rt.Method, path, nil, "Authorization", "Bearer "+tok)
			} else {
				r = e.bearer(tok, rt.Method, path, nil)
			}
			if r.code != 401 {
				t.Errorf("%s with %s: %d, want 401", name, what, r.code)
				continue
			}
			assertEnvelope(t, name+" with "+what, r, "unauthorized")
		}
		// each kind of key
		for held, tok := range keys {
			r := e.bearer(tok, rt.Method, path, map[string]any{})
			switch {
			case rt.Need == needCookie:
				if rt.Method != "GET" && r.code != 403 { // the extension's origin is cross-site to a cookie-only route
					t.Errorf("%s with a %s key from another origin: %d, want 403", name, held, r.code)
				}
				r = e.raw("", rt.Method, path, map[string]any{}, "Authorization", "Bearer "+tok)
				if r.code != 401 {
					t.Errorf("%s with a %s key: %d; keys must not manage keys (want 401)", name, held, r.code)
				}
			case rt.Need == needAnyKey || store.ScopeAllows([]string{held}, rt.Need):
				if r.code == 401 || r.code == 403 {
					t.Errorf("%s with a %s key: %d, want it let in", name, held, r.code)
				}
			default:
				if r.code != 403 {
					t.Errorf("%s with a %s key: %d, want 403", name, held, r.code)
				} else {
					assertEnvelope(t, name+" with a "+held+" key", r, "forbidden")
				}
			}
		}
		// the signed-in person is not limited by scopes
		if rt.Need == needCookie {
			if r := sam.do(rt.Method, path, map[string]any{"label": "x"}); r.code == 401 || r.code == 403 {
				t.Errorf("%s signed in: %d", name, r.code)
			}
		}
	}
}

// Layer 4: one error shape for everything, including what the router says by itself.
func TestV1ErrorsHaveOneShape(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("k", "write").Token
	assertEnvelope(t, "unknown path", e.bearer(key, "GET", "/api/v1/nothing", nil), "not_found")
	assertEnvelope(t, "wrong method", e.bearer(key, "POST", "/api/v1/me", nil), "method_not_allowed")
	assertEnvelope(t, "bad JSON", sam.do("POST", "/api/v1/keys", "{not json"), "invalid")
	assertEnvelope(t, "unknown field", sam.do("POST", "/api/v1/keys", map[string]any{"label": "x", "colour": "red"}), "invalid")
	assertEnvelope(t, "too big", sam.do("POST", "/api/v1/keys", `{"label":"`+strings.Repeat("x", 5<<20)+`"}`), "too_large")
	assertEnvelope(t, "no such key", sam.do("DELETE", "/api/v1/keys/99999", nil), "not_found")
	assertEnvelope(t, "bad id", sam.do("DELETE", "/api/v1/keys/abc", nil), "invalid")
	// a success is left alone
	if r := e.bearer(key, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("me: %d", r.code)
	}
}

func TestV1MeSaysWhoAndWhatTheKeyMayDo(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	var me struct {
		Username string   `json:"username"`
		Scopes   []string `json:"scopes"`
	}
	e.bearer(sam.mintKey("r", "read").Token, "GET", "/api/v1/me", nil).json(t, &me)
	if me.Username != "sam" || len(me.Scopes) != 1 || me.Scopes[0] != "read" {
		t.Fatalf("me: %+v", me)
	}
	if strings.Contains(string(e.bearer(sam.mintKey("r2", "read").Token, "GET", "/api/v1/me", nil).body), "isAdmin") {
		t.Error("a key's /me says something about admin")
	}
}

// Layer 6: keys.
func TestKeysHaveScopesAndNeverShowTheirSecretAgain(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "x", "scopes": []string{"admin"}}); r.code != 400 {
		t.Fatalf("an unknown access was accepted: %d", r.code)
	}
	legacy := sam.mintToken("legacy") // asks for no access: what a code always was
	k := sam.mintKey("script", "write", "read", "write")
	if got := strings.Join(k.Item.Scopes, ","); got != "read,write" {
		t.Errorf("scopes %q, want read,write (ordered, once each)", got)
	}
	if !strings.HasPrefix(k.Token, store.TokenPrefix) || k.Item.Prefix != k.Token[:len(store.TokenPrefix)+8] {
		t.Errorf("prefix %q for %q", k.Item.Prefix, k.Token)
	}
	r := sam.do("GET", "/api/v1/keys", nil)
	if strings.Contains(string(r.body), k.Token) || strings.Contains(string(r.body), k.Token[len(store.TokenPrefix)+8:]) {
		t.Fatal("the key list shows more of the secret than its first characters")
	}
	var list struct {
		Tokens []store.APIToken `json:"tokens"`
	}
	r.json(t, &list)
	scopes := map[string]string{}
	for _, tk := range list.Tokens {
		scopes[tk.Label] = strings.Join(tk.Scopes, ",")
	}
	if scopes["legacy"] != "capture" || scopes["script"] != "read,write" {
		t.Errorf("scopes in the list: %v", scopes)
	}
	// only a hash is stored
	var n int
	if err := rawDB.QueryRow(`SELECT count(*) FROM api_tokens WHERE position($1 in label||prefix)>0 OR encode(token_hash,'escape') LIKE '%'||$1||'%'`, k.Token[len(store.TokenPrefix)+8:]).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the secret is in the database: %d %v", n, err)
	}
	// the old code still works where it did
	if r := e.bearer(legacy, "GET", "/api/capture/targets", nil); r.code != 200 {
		t.Errorf("an existing code stopped working: %d", r.code)
	}
	if r := e.bearer(legacy, "GET", "/api/v1/capture/targets", nil); r.code != 200 {
		t.Errorf("an existing code on the v1 route: %d", r.code)
	}
}

func TestAReadKeyCannotCaptureAndAWriteKeyCan(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	read, write := sam.mintKey("r", "read").Token, sam.mintKey("w", "write").Token
	for _, path := range []string{"/api/capture/targets", "/api/v1/capture/targets"} {
		if r := e.bearer(read, "GET", path, nil); r.code != 403 {
			t.Errorf("a read key on %s: %d, want 403", path, r.code)
		}
		if r := e.bearer(write, "GET", path, nil); r.code != 200 {
			t.Errorf("a write key on %s: %d, want 200", path, r.code)
		}
	}
}

func TestAtMostTenKeysEvenWhenAskedAtOnce(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	if store.MaxTokens != 10 {
		t.Fatalf("the limit is %d, the plan says 10", store.MaxTokens)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	made, refused := 0, 0
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := sam.do("POST", "/api/v1/keys", map[string]any{"label": fmt.Sprint("k", i), "scopes": []string{"read"}})
			mu.Lock()
			defer mu.Unlock()
			switch r.code {
			case 201:
				made++
			case 400:
				refused++
				assertEnvelope(t, "an eleventh key", r, "key_limit")
			default:
				t.Errorf("create: %d %s", r.code, r.body)
			}
		}(i)
	}
	wg.Wait()
	var n int
	if err := rawDB.QueryRow(`SELECT count(*) FROM api_tokens WHERE user_id=$1`, sam.user.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if made != 10 || n != 10 || refused != 15 {
		t.Fatalf("made %d, stored %d, refused %d: want 10, 10, 15", made, n, refused)
	}
	// deleting one makes room for exactly one
	var list struct {
		Tokens []store.APIToken `json:"tokens"`
	}
	sam.do("GET", "/api/v1/keys", nil).json(t, &list)
	if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", list.Tokens[0].ID), nil); r.code != 204 {
		t.Fatalf("delete: %d", r.code)
	}
	sam.mintKey("again", "read")
	if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "over"}); r.code != 400 {
		t.Fatalf("over the limit again: %d", r.code)
	}
}

func TestSomeoneWithMoreThanTenKeepsThemAndMakesNoMore(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for i := 0; i < 12; i++ {
		if _, err := rawDB.Exec(`INSERT INTO api_tokens(user_id, token_hash, label) VALUES($1, decode(md5($2::text),'hex'), $2)`, sam.user.ID, fmt.Sprint("old", i)); err != nil {
			t.Fatal(err)
		}
	}
	if r := sam.do("POST", "/api/v1/keys", map[string]any{"label": "new"}); r.code != 400 {
		t.Fatalf("a person with 12 keys made another: %d", r.code)
	}
	var list struct {
		Tokens []store.APIToken `json:"tokens"`
	}
	sam.do("GET", "/api/v1/keys", nil).json(t, &list)
	if len(list.Tokens) != 12 {
		t.Fatalf("they lost keys: %d", len(list.Tokens))
	}
	for _, tk := range list.Tokens[:3] { // down to 9
		sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", tk.ID), nil)
	}
	sam.mintKey("fits", "read")
}

func TestKeysDoNotExpireAndRevokingIsImmediate(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	testStore.SetTokenIdle(0)
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now) })

	k := sam.mintKey("long lived", "read")
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("new key: %d", r.code)
	}
	now = now.Add(3 * 365 * 24 * time.Hour)
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatalf("a key unused for three years stopped working: %d", r.code)
	}
	now = now.Add(-3 * 365 * 24 * time.Hour) // the person's own sign-in is not three years old
	if n, err := testStore.PurgeTokens(context.Background()); err != nil || n != 0 {
		t.Fatalf("purge removed keys that never expire: %d %v", n, err)
	}
	if r := sam.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", k.Item.ID), nil); r.code != 204 {
		t.Fatal("delete")
	}
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 401 {
		t.Fatalf("a deleted key still works: %d", r.code)
	}
}

func TestSomeoneElsesKeyCannotBeDeleted(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	k := sam.mintKey("sam's", "read")
	if r := kim.do("DELETE", fmt.Sprintf("/api/v1/keys/%d", k.Item.ID), nil); r.code != 404 {
		t.Fatalf("kim deleted sam's key: %d", r.code)
	}
	if r := e.bearer(k.Token, "GET", "/api/v1/me", nil); r.code != 200 {
		t.Fatal("sam's key stopped working")
	}
}
