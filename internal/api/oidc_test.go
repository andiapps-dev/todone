package api

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"todone-web-api/internal/auth"
)

// fakeIDP is a small but real OpenID provider: it signs RS256 tokens, serves
// discovery and keys, and enforces PKCE and the client secret, so a login that
// succeeds proves our side did everything correctly.
type fakeIDP struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	clientID string
	secret   string

	mu    sync.Mutex
	codes map[string]idpCode

	// per-test knobs
	claims func(c map[string]any) // mutate the id_token claims
	signer *rsa.PrivateKey        // sign with a different key than the published one

	// profileInUserinfoOnly mimics Authelia's default: preferred_username and
	// name are NOT in the ID token, only at the userinfo endpoint.
	profileInUserinfoOnly bool
	userinfo              func(c map[string]any) // mutate the userinfo response
	userinfoFail          bool                   // userinfo answers 500
	noIDToken             bool                   // the token endpoint returns no id_token

	// LDAP groups the provider reports. groupsInUserinfoOnly mimics Authelia
	// (not in the ID token); noGroups sends no groups claim at all.
	groups               []string
	groupsInUserinfoOnly bool
	noGroups             bool
	// Like Authelia, groups are only released if the client asked for the
	// "groups" scope; set by authorize from the request.
	groupsScope   bool
	userinfoCalls int
}

type idpCode struct {
	challenge, nonce, redirect string
	user                       string
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIDP{key: key, clientID: "todone", secret: "s3cret", codes: map[string]idpCode{}}
	mux := http.NewServeMux()
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/jwks", "userinfo_endpoint": f.srv.URL + "/userinfo", "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/userinfo", f.userinfoHandler)
	mux.HandleFunc("/authorize", f.authorize)
	mux.HandleFunc("/token", f.token)
	return f
}

// authorize plays the part of Authelia after the user typed their password:
// it validates the request and redirects back with a code.
func (f *fakeIDP) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != f.clientID || q.Get("response_type") != "code" || q.Get("state") == "" || q.Get("nonce") == "" ||
		q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "bad authorize request", 400)
		return
	}
	f.groupsScope = strings.Contains(" "+q.Get("scope")+" ", " groups ")
	code := base64.RawURLEncoding.EncodeToString([]byte(time.Now().String()))
	f.mu.Lock()
	f.codes[code] = idpCode{challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), redirect: q.Get("redirect_uri"), user: "sam"}
	f.mu.Unlock()
	u, _ := url.Parse(q.Get("redirect_uri"))
	v := u.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	u.RawQuery = v.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (f *fakeIDP) token(w http.ResponseWriter, r *http.Request) {
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = r.FormValue("client_id"), r.FormValue("client_secret")
	}
	if id != f.clientID || secret != f.secret {
		http.Error(w, `{"error":"invalid_client"}`, 401)
		return
	}
	f.mu.Lock()
	c, ok := f.codes[r.FormValue("code")]
	delete(f.codes, r.FormValue("code")) // single use
	f.mu.Unlock()
	if !ok || r.FormValue("redirect_uri") != c.redirect {
		http.Error(w, `{"error":"invalid_grant"}`, 400)
		return
	}
	sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge {
		http.Error(w, `{"error":"invalid_grant","error_description":"PKCE verification failed"}`, 400)
		return
	}
	claims := map[string]any{
		"iss": f.srv.URL, "sub": "authelia-sub-" + c.user, "aud": f.clientID, "nonce": c.nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"preferred_username": c.user, "name": "Sam Example", "email": c.user + "@example.org",
	}
	if f.groupsScope && !f.noGroups && !f.groupsInUserinfoOnly {
		claims["groups"] = f.groups
	}
	if f.profileInUserinfoOnly {
		delete(claims, "preferred_username")
		delete(claims, "name")
		delete(claims, "email")
	}
	if f.claims != nil {
		f.claims(claims)
	}
	signKey := f.key
	if f.signer != nil {
		signKey = f.signer
	}
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: signKey}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	raw, err := jwt.Signed(sig).Claims(claims).Serialize()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	resp := map[string]any{"access_token": "at-" + c.user, "token_type": "Bearer", "expires_in": 3600, "id_token": raw}
	if f.noIDToken {
		delete(resp, "id_token")
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// userinfoHandler serves the profile for the bearer access token.
func (f *fakeIDP) userinfoHandler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.userinfoCalls++
	f.mu.Unlock()
	if f.userinfoFail {
		http.Error(w, `{"error":"server_error"}`, 500)
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	user := strings.TrimPrefix(tok, "at-")
	if !strings.HasPrefix(tok, "at-") || user == "" {
		http.Error(w, `{"error":"invalid_token"}`, 401)
		return
	}
	info := map[string]any{"sub": "authelia-sub-" + user, "preferred_username": user, "name": "Sam Example", "email": user + "@example.org"}
	if f.groupsScope && !f.noGroups {
		info["groups"] = f.groups
	}
	if f.userinfo != nil {
		f.userinfo(info)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// browser follows redirects by hand so each hop can be inspected, and keeps
// its own cookies, like one person's browser.
type browser struct {
	c *http.Client
}

func newBrowser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (b *browser) get(t *testing.T, u string) *http.Response {
	t.Helper()
	res, err := b.c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func (b *browser) status(t *testing.T, u string) int { return b.get(t, u).StatusCode }

// signIn walks the whole flow and returns the final callback response.
func (b *browser) signIn(t *testing.T, appBase, query string) (callback *http.Response, loc string) {
	t.Helper()
	r1 := b.get(t, appBase+"/auth/login"+query) // app -> provider
	if r1.StatusCode != 302 {
		t.Fatalf("login: %d", r1.StatusCode)
	}
	r2 := b.get(t, r1.Header.Get("Location")) // provider -> app callback
	if r2.StatusCode != 302 {
		t.Fatalf("authorize: %d", r2.StatusCode)
	}
	cb := b.get(t, r2.Header.Get("Location")) // callback
	return cb, cb.Header.Get("Location")
}

func idpEnv(t *testing.T) (*env, *fakeIDP) {
	t.Helper()
	idp := newFakeIDP(t)
	e := newEnv(t, envOpts{auth: func(c *auth.Config) { c.Issuer = idp.srv.URL }})
	return e, idp
}

func TestOIDCLoginEndToEnd(t *testing.T) {
	e, _ := idpEnv(t)
	b := newBrowser()

	// The redirect to the provider must carry PKCE, a state and a nonce.
	r1 := b.get(t, e.base+"/auth/login")
	loc, _ := url.Parse(r1.Header.Get("Location"))
	q := loc.Query()
	for _, k := range []string{"state", "nonce", "code_challenge"} {
		if q.Get(k) == "" {
			t.Errorf("authorize request is missing %s", k)
		}
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "todone" || q.Get("redirect_uri") != e.base+"/auth/callback" {
		t.Errorf("authorize params: %v", q)
	}

	cb, dest := b.signIn(t, e.base, "")
	if cb.StatusCode != 302 || dest != "/" {
		t.Fatalf("callback: %d -> %q", cb.StatusCode, dest)
	}
	var session *http.Cookie
	for _, c := range cb.Cookies() {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.MaxAge <= 0 {
		t.Fatalf("session cookie flags: %+v", session)
	}

	// The browser is now signed in as the provider's user.
	res, _ := b.c.Get(e.base + "/api/me")
	var me struct{ Username, DisplayName string }
	_ = json.NewDecoder(res.Body).Decode(&me)
	res.Body.Close()
	if res.StatusCode != 200 || me.Username != "sam" || me.DisplayName != "Sam Example" {
		t.Fatalf("/api/me after login: %d %+v", res.StatusCode, me)
	}
	// Logging in again reuses the same account.
	b2 := newBrowser()
	b2.signIn(t, e.base, "")
	var n int
	rawDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
	if n != 1 {
		t.Fatalf("second login created a second user (%d)", n)
	}
}

func TestOIDCRefusesForgedOrReplayedCallbacks(t *testing.T) {
	e, _ := idpEnv(t)

	t.Run("login CSRF: callback in a browser that never started the login", func(t *testing.T) {
		victim, attacker := newBrowser(), newBrowser()
		r1 := attacker.get(t, e.base+"/auth/login")
		r2 := attacker.get(t, r1.Header.Get("Location"))
		// The attacker tricks the victim's browser into completing the attacker's login.
		if code := victim.status(t, r2.Header.Get("Location")); code != 400 {
			t.Fatalf("victim browser accepted someone else's login: %d", code)
		}
	})
	t.Run("login CSRF against a victim with their own login in flight", func(t *testing.T) {
		// The victim's browser holds a valid login cookie (for THEIR state),
		// then follows the attacker's callback link. Only comparing the
		// cookie's state with the link's state stops this.
		victim, attacker := newBrowser(), newBrowser()
		victim.get(t, e.base+"/auth/login")
		r1 := attacker.get(t, e.base+"/auth/login")
		r2 := attacker.get(t, r1.Header.Get("Location"))
		if code := victim.status(t, r2.Header.Get("Location")); code != 400 {
			t.Fatalf("victim was logged in as the attacker: %d", code)
		}
	})
	t.Run("replayed callback", func(t *testing.T) {
		b := newBrowser()
		r1 := b.get(t, e.base+"/auth/login")
		r2 := b.get(t, r1.Header.Get("Location"))
		cbURL := r2.Header.Get("Location")
		if code := b.status(t, cbURL); code != 302 {
			t.Fatalf("first use: %d", code)
		}
		if code := b.status(t, cbURL); code != 400 {
			t.Fatalf("replay accepted: %d", code)
		}
	})
	t.Run("replayed callback even when the login cookie is re-sent", func(t *testing.T) {
		// The first callback clears the login cookie, which alone would make a
		// replay fail. The pending login must ALSO be single-use, so a replay
		// fails even from a client that kept the cookie.
		b := newBrowser()
		r1 := b.get(t, e.base+"/auth/login")
		var state string
		for _, c := range r1.Cookies() {
			if c.Name == "todone_login" {
				state = c.Value
			}
		}
		r2 := b.get(t, r1.Header.Get("Location"))
		cbURL := r2.Header.Get("Location")
		if code := b.status(t, cbURL); code != 302 {
			t.Fatalf("first use: %d", code)
		}
		req, _ := http.NewRequest("GET", cbURL, nil)
		req.AddCookie(&http.Cookie{Name: "todone_login", Value: state})
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Fatalf("replay with the cookie re-sent was accepted: %d", res.StatusCode)
		}
	})
	t.Run("callback without a login", func(t *testing.T) {
		if code := newBrowser().status(t, e.base+"/auth/callback?code=x&state=y"); code != 400 {
			t.Fatalf("%d", code)
		}
	})
	t.Run("provider reports an error", func(t *testing.T) {
		if code := newBrowser().status(t, e.base+"/auth/callback?error=access_denied"); code != 400 {
			t.Fatalf("%d", code)
		}
	})
	t.Run("wrong state", func(t *testing.T) {
		b := newBrowser()
		b.get(t, e.base+"/auth/login")
		if code := b.status(t, e.base+"/auth/callback?code=x&state=forged"); code != 400 {
			t.Fatalf("%d", code)
		}
	})
}

func TestOIDCRejectsBadIdentityTokens(t *testing.T) {
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	cases := []struct {
		name   string
		claims func(map[string]any)
		signer *rsa.PrivateKey
		want   int
	}{
		{"wrong audience (token for another app)", func(c map[string]any) { c["aud"] = "someone-else" }, nil, 502},
		{"wrong issuer", func(c map[string]any) { c["iss"] = "https://evil.example" }, nil, 502},
		{"expired", func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, nil, 502},
		{"nonce does not match the request", func(c map[string]any) { c["nonce"] = "someone-elses-nonce" }, nil, 502},
		{"signed with a key the provider never published", nil, other, 502},
		{"no username claim anywhere", func(c map[string]any) { delete(c, "preferred_username") }, nil, 400},
		{"blank username", func(c map[string]any) { c["preferred_username"] = "  " }, nil, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, idp := idpEnv(t)
			idp.claims, idp.signer = tc.claims, tc.signer
			if strings.Contains(tc.name, "username") {
				// With no username in the token the app asks userinfo, so the
				// provider must not offer one there either.
				idp.userinfo = func(i map[string]any) { delete(i, "preferred_username") }
			}
			cb, _ := newBrowser().signIn(t, e.base, "")
			if cb.StatusCode != tc.want {
				t.Fatalf("status %d, want %d", cb.StatusCode, tc.want)
			}
			for _, c := range cb.Cookies() {
				if c.Name == auth.SessionCookie && c.Value != "" {
					t.Fatal("a session was issued for a bad token")
				}
			}
			var n int
			rawDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
			if n != 0 {
				t.Fatal("a user was created from a bad token")
			}
		})
	}
}

func TestOIDCOnlyRedirectsToLocalPaths(t *testing.T) {
	e, _ := idpEnv(t)
	cases := map[string]string{
		"/lists/42":              "/lists/42",
		"":                       "/",
		"https://evil.example/x": "/",
		"//evil.example":         "/",
		"/\\evil.example":        "/",
		"javascript:alert(1)":    "/",
		"/ok\r\nSet-Cookie: x":   "/",                      // a real CRLF: header injection
		"/ok%0d%0aSet-Cookie: x": "/ok%0d%0aSet-Cookie: x", // only the text "%0d%0a": harmless, just a path
	}
	for ret, want := range cases {
		_, dest := newBrowser().signIn(t, e.base, "?return="+url.QueryEscape(ret))
		if dest != want {
			t.Errorf("return=%q redirected to %q, want %q", ret, dest, want)
		}
	}
}

func TestOIDCProviderDownIsAFriendlyError(t *testing.T) {
	e := newEnv(t, envOpts{auth: func(c *auth.Config) { c.Issuer = "http://127.0.0.1:1" }})
	res := newBrowser().get(t, e.base+"/auth/login")
	if res.StatusCode != 502 {
		t.Fatalf("status %d, want 502 (and not a crash)", res.StatusCode)
	}
}

func TestSessionCookieIsSecureOverHTTPS(t *testing.T) {
	// A deployment behind HTTPS must mark the cookie Secure.
	e, _ := idpEnv(t)
	a, err := auth.New(auth.Config{Issuer: e.auth.Issuer(), ClientID: "todone", ClientSecret: "s3cret", BaseURL: "https://todone.example"}, testStore)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.CookieDescription(), "Secure") {
		t.Fatalf("https deployment would issue non-Secure cookies: %s", a.CookieDescription())
	}
}

func TestOIDCProfileFromUserinfoLikeAuthelia(t *testing.T) {
	// Authelia keeps preferred_username/name out of the ID token and serves
	// them from the userinfo endpoint. This is the case that blocked the first
	// real login with "Your account has no username".
	e, idp := idpEnv(t)
	idp.profileInUserinfoOnly = true
	b := newBrowser()
	cb, dest := b.signIn(t, e.base, "")
	if cb.StatusCode != 302 || dest != "/" {
		t.Fatalf("login with the profile only in userinfo: %d -> %q", cb.StatusCode, dest)
	}
	res, _ := b.c.Get(e.base + "/api/me")
	var me struct{ Username, DisplayName string }
	_ = json.NewDecoder(res.Body).Decode(&me)
	res.Body.Close()
	if me.Username != "sam" || me.DisplayName != "Sam Example" {
		t.Fatalf("/api/me = %+v", me)
	}
	if idp.userinfoCalls != 1 {
		t.Fatalf("userinfo calls = %d, want 1", idp.userinfoCalls)
	}
}

func TestOIDCUserinfoIsNotAskedWhenTheTokenHasTheProfile(t *testing.T) {
	e, idp := idpEnv(t)
	newBrowser().signIn(t, e.base, "")
	if idp.userinfoCalls != 0 {
		t.Fatalf("userinfo was called %d times although the ID token had the username", idp.userinfoCalls)
	}
}

func TestOIDCRejectsAUserinfoProfileForSomeoneElse(t *testing.T) {
	// The userinfo subject must equal the ID token's, or a profile for another
	// person could be spliced into this login.
	e, idp := idpEnv(t)
	idp.profileInUserinfoOnly = true
	idp.userinfo = func(i map[string]any) { i["sub"] = "someone-else"; i["preferred_username"] = "admin" }
	cb, _ := newBrowser().signIn(t, e.base, "")
	if cb.StatusCode != 502 {
		t.Fatalf("status %d, want 502", cb.StatusCode)
	}
	var n int
	rawDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatal("a user was created from a mismatched profile")
	}
}

func TestOIDCUserinfoFailureIsAFriendlyError(t *testing.T) {
	e, idp := idpEnv(t)
	idp.profileInUserinfoOnly = true
	idp.userinfoFail = true
	cb, _ := newBrowser().signIn(t, e.base, "")
	if cb.StatusCode != 502 {
		t.Fatalf("status %d, want 502", cb.StatusCode)
	}
	for _, c := range cb.Cookies() {
		if c.Name == auth.SessionCookie && c.Value != "" {
			t.Fatal("a session was issued although the profile could not be read")
		}
	}
}

// ---- LDAP group access ----

func gatedEnv(t *testing.T, groups ...string) (*env, *fakeIDP) {
	t.Helper()
	idp := newFakeIDP(t)
	idp.groups = groups
	e := newEnv(t, envOpts{auth: func(c *auth.Config) {
		c.Issuer = idp.srv.URL
		c.UserGroup, c.AdminGroup = "App-ToDone", "App-ToDone-Admin"
	}})
	return e, idp
}

func me(t *testing.T, b *browser, base string) (code int, who struct {
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
}) {
	t.Helper()
	res, err := b.c.Get(base + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_ = json.NewDecoder(res.Body).Decode(&who)
	return res.StatusCode, who
}

func userCount(t *testing.T) int {
	var n int
	rawDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
	return n
}

func TestOnlyGroupMembersMaySignIn(t *testing.T) {
	cases := []struct {
		name   string
		groups []string
		admin  bool
	}{
		{"a member", []string{"App-ToDone"}, false},
		{"a member among other groups", []string{"Domain Users", "App-Komga", "App-ToDone"}, false},
		{"an admin", []string{"App-ToDone-Admin"}, true},
		{"an admin who is also a member", []string{"App-ToDone", "App-ToDone-Admin"}, true},
		{"group names match regardless of case", []string{"app-todone"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := gatedEnv(t, tc.groups...)
			b := newBrowser()
			cb, _ := b.signIn(t, e.base, "")
			if cb.StatusCode != 302 {
				t.Fatalf("login refused: %d", cb.StatusCode)
			}
			code, who := me(t, b, e.base)
			if code != 200 || who.Username != "sam" || who.IsAdmin != tc.admin {
				t.Fatalf("me = %d %+v, want admin=%v", code, who, tc.admin)
			}
		})
	}
}

func TestPeopleOutsideTheGroupsAreRefused(t *testing.T) {
	cases := map[string][]string{
		"in other groups only":            {"Domain Users", "App-Komga", "App-Komga-Admin"},
		"in no groups at all":             {},
		"a similar but different name":    {"App-ToDone-Viewer", "ToDone", "App-ToDon"},
		"a group that merely contains it": {"Not-App-ToDone"},
	}
	for name, groups := range cases {
		t.Run(name, func(t *testing.T) {
			e, _ := gatedEnv(t, groups...)
			b := newBrowser()
			cb, _ := b.signIn(t, e.base, "")
			if cb.StatusCode != 403 {
				t.Fatalf("status %d, want 403", cb.StatusCode)
			}
			for _, c := range cb.Cookies() {
				if c.Name == auth.SessionCookie && c.Value != "" {
					t.Fatal("a session was issued to someone outside the groups")
				}
			}
			if userCount(t) != 0 {
				t.Fatal("an account was created for someone outside the groups")
			}
			if code, _ := me(t, b, e.base); code != 401 {
				t.Fatalf("/api/me = %d", code)
			}
		})
	}
}

func TestRefusalNamesTheGroupToAskFor(t *testing.T) {
	e, _ := gatedEnv(t, "Domain Users")
	b := newBrowser()
	r1 := b.get(t, e.base+"/auth/login")
	r2 := b.get(t, r1.Header.Get("Location"))
	res, err := b.c.Get(r2.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 403 || !strings.Contains(string(body), "App-ToDone") {
		t.Fatalf("%d %q: the message should say which group to ask for", res.StatusCode, body)
	}
}

func TestGroupsFromUserinfoLikeAuthelia(t *testing.T) {
	// Authelia keeps groups out of the ID token as it does the profile.
	e, idp := gatedEnv(t, "App-ToDone-Admin")
	idp.groupsInUserinfoOnly = true
	b := newBrowser()
	if cb, _ := b.signIn(t, e.base, ""); cb.StatusCode != 302 {
		t.Fatalf("login: %d", cb.StatusCode)
	}
	if code, who := me(t, b, e.base); code != 200 || !who.IsAdmin {
		t.Fatalf("groups from userinfo were not honoured: %d %+v", code, who)
	}
	if idp.userinfoCalls != 1 {
		t.Fatalf("userinfo calls = %d", idp.userinfoCalls)
	}
}

func TestNoGroupInformationMeansNoAccess(t *testing.T) {
	// If the provider is not configured to send groups, the app cannot tell a
	// family member from a stranger: it must refuse everyone, not admit everyone.
	e, idp := gatedEnv(t)
	idp.noGroups = true
	b := newBrowser()
	r1 := b.get(t, e.base+"/auth/login")
	r2 := b.get(t, r1.Header.Get("Location"))
	res, err := b.c.Get(r2.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 403 {
		t.Fatalf("status %d, want 403", res.StatusCode)
	}
	// A misconfigured provider is a different problem from an unauthorised
	// person, and the message must say so (it tells an admin what to fix).
	if !strings.Contains(string(body), "could not check which groups") {
		t.Fatalf("message %q does not explain the groups could not be checked", body)
	}
	if userCount(t) != 0 {
		t.Fatal("an account was created without any group information")
	}
}

func TestRemovingSomeoneFromTheGroupEndsTheirSessions(t *testing.T) {
	e, idp := gatedEnv(t, "App-ToDone")
	b := newBrowser()
	b.signIn(t, e.base, "")
	if code, _ := me(t, b, e.base); code != 200 {
		t.Fatalf("first sign-in: %d", code)
	}

	idp.groups = []string{"Domain Users"} // removed from App-ToDone in LDAP
	other := newBrowser()
	if cb, _ := other.signIn(t, e.base, ""); cb.StatusCode != 403 {
		t.Fatalf("a removed member signed in again: %d", cb.StatusCode)
	}
	if code, _ := me(t, b, e.base); code != 401 {
		t.Fatalf("the session they already held survived their removal: %d", code)
	}
}

func TestSignInRefreshesGroupsAndAdminStatus(t *testing.T) {
	e, idp := gatedEnv(t, "App-ToDone", "App-ToDone-Admin")
	b := newBrowser()
	b.signIn(t, e.base, "")
	if _, who := me(t, b, e.base); !who.IsAdmin {
		t.Fatal("not an admin at first")
	}
	idp.groups = []string{"App-ToDone"} // demoted in LDAP
	b2 := newBrowser()
	b2.signIn(t, e.base, "")
	if _, who := me(t, b2, e.base); who.IsAdmin {
		t.Fatal("still an admin after being removed from the admin group")
	}
}

func TestSessionsHaveAHardLifetime(t *testing.T) {
	e, _ := gatedEnv(t, "App-ToDone")
	testStore.SetSessionMaxAge(30 * 24 * time.Hour)
	t.Cleanup(func() { testStore.SetSessionMaxAge(0); testStore.SetClock(time.Now) })

	b := newBrowser()
	b.signIn(t, e.base, "")
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	// Used every few weeks, the sliding expiry would keep this alive forever.
	for i := 0; i < 3; i++ {
		now = now.Add(9 * 24 * time.Hour)
		if code, _ := me(t, b, e.base); code != 200 {
			t.Fatalf("an active session ended early (day %d): %d", (i+1)*9, code)
		}
	}
	now = now.Add(5 * 24 * time.Hour) // day 32: past the hard limit
	if code, _ := me(t, b, e.base); code != 401 {
		t.Fatalf("a 32-day-old session is still valid: %d", code)
	}
}

func TestABlockedPersonCannotSignIn(t *testing.T) {
	e, _ := gatedEnv(t, "App-ToDone")
	first := newBrowser()
	first.signIn(t, e.base, "")
	var id string
	rawDB.QueryRow(`SELECT id FROM users WHERE username='sam'`).Scan(&id)
	if err := testStore.RevokeUser(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	cb, _ := newBrowser().signIn(t, e.base, "")
	if cb.StatusCode != 403 {
		t.Fatalf("a blocked person signed in: %d", cb.StatusCode)
	}
	if code, _ := me(t, first, e.base); code != 401 {
		t.Fatalf("a blocked person's existing session still works: %d", code)
	}
	if err := testStore.RestoreUser(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if cb, _ := newBrowser().signIn(t, e.base, ""); cb.StatusCode != 302 {
		t.Fatalf("a restored person cannot sign in: %d", cb.StatusCode)
	}
}

// The block must hold even where the sessions were not deleted (defence in
// depth: the flag itself kills a session, not just the clean-up that revoke does).
func TestTheBlockFlagAloneKillsASession(t *testing.T) {
	e := newEnv(t)
	kim := e.signIn("kim")
	if r := kim.do("GET", "/api/me", nil); r.code != 200 {
		t.Fatalf("before: %d", r.code)
	}
	if _, err := rawDB.Exec(`UPDATE users SET disabled=true WHERE id=$1`, kim.user.ID); err != nil {
		t.Fatal(err)
	}
	if r := kim.do("GET", "/api/me", nil); r.code != 401 {
		t.Fatalf("a blocked person's still-stored session works: %d", r.code)
	}
}
