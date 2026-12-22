package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// Sign-in with a username and password that ToDone keeps itself (AUTH_MODE=local). These drive the real routes over
// HTTP against the real database.

func localEnv(t *testing.T, mut ...func(*auth.Config)) *env {
	return newEnv(t, envOpts{auth: func(c *auth.Config) {
		c.Local = true
		for _, m := range mut {
			m(c)
		}
	}})
}

// browser is a client that keeps cookies and never follows redirects, so each answer can be looked at.
type formClient struct {
	t       *testing.T
	e       *env
	cookies map[string]string
}

func (e *env) formClient() *formClient {
	return &formClient{t: e.t, e: e, cookies: map[string]string{}}
}

func (b *formClient) do(method, path string, form url.Values, hdr ...string) (int, string, http.Header) {
	b.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, _ := http.NewRequest(method, b.e.base+path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	for k, v := range b.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	for _, ck := range res.Cookies() {
		if ck.MaxAge < 0 {
			delete(b.cookies, ck.Name)
		} else {
			b.cookies[ck.Name] = ck.Value
		}
	}
	return res.StatusCode, string(out), res.Header
}

// formToken loads a page and returns the CSRF token its form carries.
func (b *formClient) formToken(path string) string {
	b.t.Helper()
	code, body, _ := b.do("GET", path, nil)
	if code != 200 {
		b.t.Fatalf("GET %s: %d %s", path, code, body)
	}
	m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		b.t.Fatalf("no csrf field on %s", path)
	}
	return m[1]
}

func (b *formClient) login(user, pass string) (int, string, http.Header) {
	b.t.Helper()
	tok := b.formToken("/auth/login")
	return b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {user}, "password": {pass}})
}

func (b *formClient) signedIn() bool {
	code, _, _ := b.do("GET", "/api/me", nil)
	return code == 200
}

const goodPass = "correct horse battery"

// addLocal makes a local account with a password already set.
func addLocal(t *testing.T, name, pass string, admin bool) store.User {
	t.Helper()
	u, err := testStore.CreateLocalUser(context.Background(), name, strings.ToUpper(name[:1])+name[1:], admin)
	if err != nil {
		t.Fatal(err)
	}
	if pass != "" {
		h, _ := auth.HashPassword(pass)
		if err := testStore.SetPassword(context.Background(), u.ID, h); err != nil {
			t.Fatal(err)
		}
	}
	return u
}

// adminPerson is a signed-in local admin, for calling the admin routes.
func (e *env) adminPerson(name string) *person {
	e.t.Helper()
	u := addLocal(e.t, name, goodPass, true)
	tok, err := testStore.CreateSession(context.Background(), u.ID, "test", time.Hour)
	if err != nil {
		e.t.Fatal(err)
	}
	return &person{e: e, user: u, token: tok}
}

func TestLocalLoginPageAndSignIn(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()

	code, body, h := b.do("GET", "/auth/login?return=/lists", nil)
	if code != 200 || !strings.Contains(body, `name="password"`) || !strings.Contains(body, `value="/lists"`) {
		t.Fatalf("login page: %d %s", code, body)
	}
	if !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("login page headers: %v", h)
	}
	if strings.Contains(body, "Create an account") {
		t.Fatal("sign-up offered while it is off")
	}
	// An address that is not on this site is not followed after sign-in.
	tok := b.formToken("/auth/login?return=https://evil.example")
	code, _, h = b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"Ada"}, "password": {goodPass}, "return": {"https://evil.example"}})
	if code != 303 || h.Get("Location") != "/" {
		t.Fatalf("sign in: %d %v", code, h)
	}
	if !b.signedIn() {
		t.Fatal("not signed in after a good password")
	}
	code, body, _ = b.do("GET", "/api/me", nil)
	if !strings.Contains(body, `"local":true`) {
		t.Fatalf("/api/me does not say it is local: %d %s", code, body)
	}
	// The sign-in is remembered, and a new sign-in is a new session.
	first := b.cookies[auth.SessionCookie]
	b2 := e.formClient()
	b2.login("ada", goodPass)
	if b2.cookies[auth.SessionCookie] == first || !b.signedIn() {
		t.Fatal("a second sign-in should be its own session and leave the first alone")
	}
}

func TestLocalLoginRefusals(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	addLocal(t, "pending", "", false) // invited, no password yet
	blocked := addLocal(t, "bob", goodPass, false)
	if err := testStore.RevokeUser(context.Background(), blocked.ID); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ user, pass string }{{"ada", "wrong password"}, {"nobody", goodPass}, {"pending", ""}, {"pending", goodPass}, {"ada", strings.Repeat("x", 300)}} {
		b := e.formClient()
		code, body, _ := b.login(c.user, c.pass)
		if code != 401 || !strings.Contains(body, "That username and password don&#39;t match.") || b.signedIn() {
			t.Fatalf("%q/%q: %d %s", c.user, c.pass, code, body)
		}
	}
	// A person an admin has turned off is told so, but only after proving the password.
	b := e.formClient()
	if code, body, _ := b.login("bob", goodPass); code != 403 || !strings.Contains(body, "turned off") || b.signedIn() {
		t.Fatalf("blocked: %d %s", code, body)
	}
	if code, body, _ := b.login("bob", "wrong password"); code != 401 || strings.Contains(body, "turned off") {
		t.Fatalf("blocked, wrong password leaks the block: %d", code)
	}
}

func TestLocalLoginNeedsTheFormsToken(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()
	tok := b.formToken("/auth/login")
	form := func(csrf string) url.Values {
		return url.Values{"csrf": {csrf}, "username": {"ada"}, "password": {goodPass}}
	}
	for name, tc := range map[string]struct {
		csrf string
		hdr  []string
	}{
		"wrong token":  {csrf: "nope"},
		"no token":     {csrf: ""},
		"other origin": {csrf: tok, hdr: []string{"Origin", "https://evil.example"}},
		"bad origin":   {csrf: tok, hdr: []string{"Origin", "http://[::1"}},
	} {
		code, body, _ := b.do("POST", "/auth/login", form(tc.csrf), tc.hdr...)
		if code != 403 || b.signedIn() {
			t.Fatalf("%s: %d", name, code)
		}
		// A form refused for its token says what to do and offers the way back, rather than ending on a line of plain text.
		// (One from another site never reaches the page: the API's own cross-origin refusal answers it first.)
		if (name == "wrong token" || name == "no token") && !strings.Contains(body, "Back to sign in") {
			t.Fatalf("%s: no way back: %q", name, body)
		}
	}
	// No cookie at all (a page on another site cannot set ours).
	fresh := e.formClient()
	if code, _, _ := fresh.do("POST", "/auth/login", form(tok)); code != 403 {
		t.Fatalf("no csrf cookie: %d", code)
	}
	// The same-site origin is fine.
	if code, _, _ := b.do("POST", "/auth/login", form(tok), "Origin", e.base); code != 303 {
		t.Fatalf("same origin: %d", code)
	}
	// A body that is not a form.
	if code, _, _ := b.do("POST", "/auth/login", nil); code != 403 {
		t.Fatalf("empty post: %d", code)
	}
}

func TestLocalLoginIsThrottled(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	addLocal(t, "eve", goodPass, false)
	b := e.formClient()
	for i := 0; i < 8; i++ {
		if code, _, _ := b.login("ada", "guess number "+string(rune('a'+i))); code != 401 {
			t.Fatalf("try %d: %d", i, code)
		}
	}
	// Even the right password is refused now, for that name, from anywhere.
	other := e.formClient()
	code, body, h := other.login("ada", goodPass)
	if code != 429 || h.Get("Retry-After") == "" || !strings.Contains(body, "Too many tries") || other.signedIn() {
		t.Fatalf("after 8 failures: %d %s", code, body)
	}
	// Someone else is not held up by it.
	if code, _, _ := other.login("eve", goodPass); code != 303 {
		t.Fatalf("another person: %d", code)
	}
}

func TestLocalLoginIsThrottledPerAddress(t *testing.T) {
	e := localEnv(t, func(c *auth.Config) { c.TrustProxy = true })
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()
	for i := 0; i < 60; i++ {
		tok := b.formToken("/auth/login")
		b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"u" + strings.Repeat("x", i%5) + string(rune('a'+i%20))}, "password": {"x"}},
			"X-Forwarded-For", "1.2.3.4, 9.9.9.9")
	}
	tok := b.formToken("/auth/login")
	code, _, _ := b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"ada"}, "password": {goodPass}}, "X-Forwarded-For", "6.6.6.6, 9.9.9.9")
	if code != 429 {
		t.Fatalf("the last address in the header is who the proxy saw: %d", code)
	}
	// A different address is fine.
	if code, _, _ := b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"ada"}, "password": {goodPass}}, "X-Forwarded-For", "5.5.5.5"); code != 303 {
		t.Fatalf("other address: %d", code)
	}
}

func TestLocalLoginIgnoresForwardedHeaderUnlessTrusted(t *testing.T) {
	e := localEnv(t) // TrustProxy off
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()
	for i := 0; i < 61; i++ {
		tok := b.formToken("/auth/login")
		b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"n" + string(rune('a'+i%20)) + strings.Repeat("y", i/20)}, "password": {"x"}}, "X-Forwarded-For", "10.0.0."+string(rune('0'+i%9)))
	}
	// Changing the header did not give a fresh allowance: it is the connection's own address that counts.
	tok := b.formToken("/auth/login")
	if code, _, _ := b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {"ada"}, "password": {goodPass}}, "X-Forwarded-For", "7.7.7.7"); code != 429 {
		t.Fatalf("spoofed header bought a fresh allowance: %d", code)
	}
}

func TestInviteLinkSetsAPasswordOnce(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")

	r := admin.do("POST", "/api/admin/people", map[string]any{"username": " Kim ", "displayName": "Kim K"})
	var made struct{ ID, Username, Link string }
	r.json(t, &made)
	if r.code != 201 || made.Username != "kim" || !strings.HasPrefix(made.Link, e.base+"/auth/link/") {
		t.Fatalf("add person: %d %s", r.code, r.body)
	}
	path := strings.TrimPrefix(made.Link, e.base)

	b := e.formClient()
	code, body, h := b.do("GET", path, nil)
	if code != 200 || !strings.Contains(body, "Welcome, Kim K") || h.Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("link page: %d %s", code, body)
	}
	tok := b.formToken(path)
	secret := strings.TrimPrefix(path, "/auth/link/")
	post := func(pw, confirm string) (int, string, http.Header) {
		return b.do("POST", "/auth/link", url.Values{"csrf": {tok}, "token": {secret}, "password": {pw}, "confirm": {confirm}})
	}
	if code, body, _ := post(goodPass, "different"); code != 400 || !strings.Contains(body, "two passwords are different") {
		t.Fatalf("mismatch: %d %s", code, body)
	}
	if code, body, _ := post("short", "short"); code != 400 || !strings.Contains(body, "at least 10") {
		t.Fatalf("short: %d %s", code, body)
	}
	if code, body, _ := post("KIM", "KIM"); code != 400 {
		t.Fatalf("too short and the username: %d %s", code, body)
	}
	if code, body, _ := post("kimkimkim"+"k", "kimkimkim"+"k"); code != 303 {
		t.Fatalf("a password that merely contains the name should do: %d %s", code, body)
	}
	if !b.signedIn() {
		t.Fatal("not signed in after choosing a password")
	}
	// The link is spent.
	other := e.formClient()
	if code, body, _ := other.do("GET", path, nil); code != 410 || !strings.Contains(body, "expired") {
		t.Fatalf("spent link: %d %s", code, body)
	}
	if code, _, _ := post(goodPass, goodPass); code != 410 {
		t.Fatalf("spent link posted: %d", code)
	}
	if code, _, _ := other.login("kim", "kimkimkimk"); code != 303 {
		t.Fatalf("sign in with the new password: %d", code)
	}
	// Garbage link.
	if code, _, _ := other.do("GET", "/auth/link/not-a-real-link", nil); code != 410 {
		t.Fatalf("unknown link: %d", code)
	}
}

func TestPasswordRulesOnTheLinkPage(t *testing.T) {
	e := localEnv(t)
	u := addLocal(t, "lee", "", false)
	secret, err := testStore.CreateLink(context.Background(), u.ID, store.LinkInvite, "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	b := e.formClient()
	tok := b.formToken("/auth/link/" + secret)
	long := strings.Repeat("a", 201)
	for pw, want := range map[string]string{long: "at most 200", "lee": "at least 10"} {
		code, body, _ := b.do("POST", "/auth/link", url.Values{"csrf": {tok}, "token": {secret}, "password": {pw}, "confirm": {pw}})
		if code != 400 || !strings.Contains(body, want) {
			t.Fatalf("%q: %d %s", pw[:3], code, body)
		}
	}
}

func TestAdminCanGiveAResetLink(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	kim := addLocal(t, "kim", goodPass, false)
	old := e.formClient()
	old.login("kim", goodPass)

	r := admin.do("POST", "/api/admin/users/"+kim.ID+"/link", nil)
	var got struct{ Link string }
	r.json(t, &got)
	if r.code != 200 || got.Link == "" {
		t.Fatalf("reset link: %d %s", r.code, r.body)
	}
	path := strings.TrimPrefix(got.Link, e.base)
	b := e.formClient()
	if _, body, _ := b.do("GET", path, nil); !strings.Contains(body, "Reset your password") {
		t.Fatalf("expected a reset page: %s", body)
	}
	tok := b.formToken(path)
	new := "a brand new password"
	if code, _, _ := b.do("POST", "/auth/link", url.Values{"csrf": {tok}, "token": {strings.TrimPrefix(path, "/auth/link/")}, "password": {new}, "confirm": {new}}); code != 303 {
		t.Fatalf("reset: %d", code)
	}
	if old.signedIn() {
		t.Fatal("an old session survived a password reset")
	}
	if code, _, _ := e.formClient().login("kim", goodPass); code != 401 {
		t.Fatalf("old password still works: %d", code)
	}
	// A person who never chose a password gets an invitation, not a reset.
	pending := addLocal(t, "pen", "", false)
	r = admin.do("POST", "/api/admin/users/"+pending.ID+"/link", nil)
	r.json(t, &got)
	if _, body, _ := e.formClient().do("GET", strings.TrimPrefix(got.Link, e.base), nil); !strings.Contains(body, "Welcome, Pen") {
		t.Fatalf("expected a welcome page: %s", body)
	}
}

// A blocked person cannot use a link, so giving one out only produced an "expired" page that looked like a fault. The
// admin is told to unblock first, and a link given out before the block does not come back to life when they are unblocked.
func TestResetLinkForABlockedPerson(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	kim := addLocal(t, "kim", goodPass, false)

	// A link already out before the block.
	var before struct{ Link string }
	admin.do("POST", "/api/admin/users/"+kim.ID+"/link", nil).json(t, &before)

	if r := admin.do("POST", "/api/admin/users/"+kim.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("block: %d %s", r.code, r.body)
	}
	r := admin.do("POST", "/api/admin/users/"+kim.ID+"/link", nil)
	if r.code != 409 || !strings.Contains(string(r.body), "unblock") {
		t.Fatalf("a link for a blocked person: %d %s", r.code, r.body)
	}

	if r := admin.do("POST", "/api/admin/users/"+kim.ID+"/restore", nil); r.code != 204 {
		t.Fatalf("unblock: %d %s", r.code, r.body)
	}
	// The link from before the block is spent; a new one works.
	if code, _, _ := e.formClient().do("GET", strings.TrimPrefix(before.Link, e.base), nil); code != 410 {
		t.Fatalf("a link given out before the block works after unblocking: %d", code)
	}
	var fresh struct{ Link string }
	r = admin.do("POST", "/api/admin/users/"+kim.ID+"/link", nil)
	r.json(t, &fresh)
	if r.code != 200 {
		t.Fatalf("after unblocking: %d %s", r.code, r.body)
	}
	if code, _, _ := e.formClient().do("GET", strings.TrimPrefix(fresh.Link, e.base), nil); code != 200 {
		t.Fatalf("the new link: %d", code)
	}
}

func TestLocalAdminRoutes(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	member := e.signIn("mia")

	for _, c := range [][2]string{{"POST", "/api/admin/people"}, {"POST", "/api/admin/users/" + member.user.ID + "/link"}, {"PUT", "/api/admin/users/" + member.user.ID + "/role"}, {"PUT", "/api/admin/users/" + member.user.ID + "/name"}} {
		if r := member.do(c[0], c[1], map[string]any{}); r.code != 403 {
			t.Fatalf("%s %s as a member: %d", c[0], c[1], r.code)
		}
	}
	bad := func(body any, want int, why string) {
		t.Helper()
		if r := admin.do("POST", "/api/admin/people", body); r.code != want {
			t.Fatalf("%s: %d %s", why, r.code, r.body)
		}
	}
	bad(map[string]any{"username": "x"}, 400, "one letter")
	bad(map[string]any{"username": "has space"}, 400, "space")
	bad(map[string]any{"username": "fine", "displayName": strings.Repeat("n", 61)}, 400, "long name")
	bad(map[string]any{"username": "fine", "surprise": 1}, 400, "unknown field")
	bad(map[string]any{"username": "fine"}, 201, "ok")
	bad(map[string]any{"username": "FINE"}, 409, "duplicate")

	if r := admin.do("POST", "/api/admin/users/not-an-id/link", nil); r.code != 400 {
		t.Fatalf("bad id: %d", r.code)
	}
	if r := admin.do("POST", "/api/admin/users/"+member.user.ID+"/link", nil); r.code != 404 {
		t.Fatalf("a link for someone who signs in elsewhere: %d", r.code)
	}

	// The list says who is a local account and who has a password.
	r := admin.do("GET", "/api/admin/users", nil)
	var list struct {
		Users []struct {
			Username    string
			Local       bool
			HasPassword bool
		}
	}
	r.json(t, &list)
	seen := map[string][2]bool{}
	for _, u := range list.Users {
		seen[u.Username] = [2]bool{u.Local, u.HasPassword}
	}
	if seen["fine"] != [2]bool{true, false} || seen["boss"] != [2]bool{true, true} || seen["mia"] != [2]bool{false, false} {
		t.Fatalf("admin list: %v", seen)
	}
}

func TestLocalAdminRoleKeepsOneAdmin(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	second := addLocal(t, "sec", goodPass, false)

	role := func(id string, v bool) resp {
		return admin.do("PUT", "/api/admin/users/"+id+"/role", map[string]any{"isAdmin": v})
	}
	if r := role(admin.user.ID, false); r.code != 409 {
		t.Fatalf("demoting the only admin: %d %s", r.code, r.body)
	}
	if r := role(second.ID, true); r.code != 204 {
		t.Fatalf("promote: %d", r.code)
	}
	if r := role(admin.user.ID, false); r.code != 204 {
		t.Fatalf("demote with another admin there: %d", r.code)
	}
	if r := admin.do("GET", "/api/admin/users", nil); r.code != 403 {
		t.Fatalf("a demoted admin keeps admin power: %d", r.code)
	}
	// The one who is left (and cannot be a non-local person: roles are for local accounts only).
	sec := &person{e: e, user: second}
	sec.token, _ = testStore.CreateSession(context.Background(), second.ID, "t", time.Hour)
	if r := sec.do("PUT", "/api/admin/users/not-an-id/role", map[string]any{"isAdmin": true}); r.code != 400 {
		t.Fatalf("bad id: %d", r.code)
	}
	if r := sec.do("PUT", "/api/admin/users/"+newTestID()+"/role", map[string]any{"isAdmin": true}); r.code != 404 {
		t.Fatalf("unknown id: %d", r.code)
	}
	if r := sec.do("PUT", "/api/admin/users/"+newTestID()+"/role", map[string]any{"isAdmin": false}); r.code != 404 {
		t.Fatalf("demote unknown id (another admin exists): %d", r.code)
	}
}

func TestBlockingTheLastLocalAdminIsRefused(t *testing.T) {
	e := localEnv(t)
	only := e.adminPerson("boss")
	other := addLocal(t, "sec", goodPass, true)
	// An administrator of some other kind (not a local account) cannot stand in for the one who is left.
	outsider := e.signIn("out")
	if _, err := rawDB.Exec(`UPDATE users SET is_admin=true WHERE id=$1`, outsider.user.ID); err != nil {
		t.Fatal(err)
	}
	if r := outsider.do("POST", "/api/admin/users/"+other.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("blocking one of two local admins: %d %s", r.code, r.body)
	}
	if r := outsider.do("POST", "/api/admin/users/"+only.user.ID+"/revoke", nil); r.code != 409 {
		t.Fatalf("blocking the last local admin: %d %s", r.code, r.body)
	}
	if r := only.do("GET", "/api/admin/users", nil); r.code != 200 {
		t.Fatalf("the last admin was blocked anyway: %d", r.code)
	}
	if r := outsider.do("POST", "/api/admin/users/"+other.ID+"/restore", nil); r.code != 204 {
		t.Fatalf("restore: %d", r.code)
	}
	if r := outsider.do("POST", "/api/admin/users/"+only.user.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("blocking one of two local admins again: %d", r.code)
	}
}

func TestLocalAdminRenamesAPerson(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	member := e.signIn("mia") // signs in elsewhere: its name is not ours to change
	lee := addLocal(t, "lee", goodPass, false)

	name := func(id string, body any) resp { return admin.do("PUT", "/api/admin/users/"+id+"/name", body) }
	shown := func() string {
		var list struct {
			Users []struct{ ID, DisplayName string }
		}
		admin.do("GET", "/api/admin/users", nil).json(t, &list)
		for _, u := range list.Users {
			if u.ID == lee.ID {
				return u.DisplayName
			}
		}
		return "?"
	}
	if r := (&person{e: e, user: lee}).do("PUT", "/api/admin/users/"+lee.ID+"/name", map[string]any{"displayName": "x"}); r.code != 401 && r.code != 403 {
		t.Fatalf("a person without a session renamed someone: %d", r.code)
	}
	if r := member.do("PUT", "/api/admin/users/"+lee.ID+"/name", map[string]any{"displayName": "Mine"}); r.code != 403 {
		t.Fatalf("a member renamed someone: %d", r.code)
	}
	if r := name(lee.ID, map[string]any{"displayName": "  Lee Park "}); r.code != 200 || shown() != "Lee Park" {
		t.Fatalf("rename: %d %s, shown %q", r.code, r.body, shown())
	}
	if r := name(lee.ID, map[string]any{"displayName": ""}); r.code != 200 || shown() != "lee" {
		t.Fatalf("an empty name goes back to the username: %d, shown %q", r.code, shown())
	}
	if r := name(lee.ID, map[string]any{"displayName": strings.Repeat("n", 61)}); r.code != 400 {
		t.Fatalf("long name: %d", r.code)
	}
	if r := name(lee.ID, map[string]any{"displayName": "x", "surprise": 1}); r.code != 400 {
		t.Fatalf("unknown field: %d", r.code)
	}
	if r := name("not-an-id", map[string]any{"displayName": "x"}); r.code != 400 {
		t.Fatalf("bad id: %d", r.code)
	}
	if r := name(newTestID(), map[string]any{"displayName": "x"}); r.code != 404 {
		t.Fatalf("unknown id: %d", r.code)
	}
	if r := name(member.user.ID, map[string]any{"displayName": "x"}); r.code != 404 {
		t.Fatalf("someone who signs in elsewhere: %d", r.code)
	}
	if shown() != "lee" {
		t.Fatalf("failed renames changed the name to %q", shown())
	}
}

func TestLocalAdminRoutesAreOffWithAnIdentityProvider(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn("boss")
	if _, err := rawDB.Exec(`UPDATE users SET is_admin=true WHERE id=$1`, admin.user.ID); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"POST", "/api/admin/people"}, {"POST", "/api/admin/users/" + admin.user.ID + "/link"}, {"PUT", "/api/admin/users/" + admin.user.ID + "/role"}, {"PUT", "/api/admin/users/" + admin.user.ID + "/name"}} {
		if r := admin.do(c[0], c[1], map[string]any{}); r.code != 404 {
			t.Fatalf("%s %s: %d", c[0], c[1], r.code)
		}
	}
	if r := admin.do("POST", "/api/me/password", map[string]any{"current": "a", "new": "b"}); r.code != 404 {
		t.Fatalf("change password with OIDC: %d", r.code)
	}
	b := e.formClient()
	for _, c := range [][2]string{{"POST", "/auth/login"}, {"GET", "/auth/link/x"}, {"POST", "/auth/link"}, {"GET", "/auth/signup"}, {"POST", "/auth/signup"}} {
		if code, _, _ := b.do(c[0], c[1], nil); code != 404 && code != 405 {
			t.Fatalf("%s %s with OIDC: %d", c[0], c[1], code)
		}
	}
	// And the handlers refuse on their own, should a route ever be wired by mistake.
	a := e.auth
	for _, h := range []http.HandlerFunc{a.LoginPost, a.Link, a.LinkPost, a.SignupPage, a.SignupPost} {
		rec := &recorder{h: http.Header{}}
		h(rec, mustReq("POST", "/x"))
		if rec.code != 404 {
			t.Fatalf("handler answered %d without local mode", rec.code)
		}
	}
	if link, err := a.FirstRun(context.Background(), "", ""); link != "" || err != nil {
		t.Fatalf("first run without local mode: %q %v", link, err)
	}
}

func TestSignupIsOffUnlessAllowed(t *testing.T) {
	e := localEnv(t)
	b := e.formClient()
	if code, _, _ := b.do("GET", "/auth/signup", nil); code != 404 {
		t.Fatalf("signup page while off: %d", code)
	}
	if code, _, _ := b.do("POST", "/auth/signup", url.Values{"csrf": {"x"}}); code != 404 {
		t.Fatalf("signup post while off: %d", code)
	}
}

func TestSignup(t *testing.T) {
	e := localEnv(t, func(c *auth.Config) { c.AllowSignup = true })
	addLocal(t, "taken", goodPass, false)
	b := e.formClient()
	if _, body, _ := b.do("GET", "/auth/login", nil); !strings.Contains(body, "Create an account") {
		t.Fatal("sign-up not offered on the sign-in page")
	}
	tok := b.formToken("/auth/signup")
	post := func(user, pw, confirm string) (int, string, http.Header) {
		return b.do("POST", "/auth/signup", url.Values{"csrf": {tok}, "username": {user}, "password": {pw}, "confirm": {confirm}})
	}
	for _, c := range []struct {
		user, pw, confirm, want string
		code                    int
	}{
		{"x", goodPass, goodPass, "Usernames are", 400},
		{"new one", goodPass, goodPass, "Usernames are", 400},
		{"newbie", goodPass, "other", "different", 400},
		{"newbie", "short", "short", "at least 10", 400},
		{"taken", goodPass, goodPass, "taken", 409},
	} {
		if code, body, _ := post(c.user, c.pw, c.confirm); code != c.code || !strings.Contains(body, c.want) || b.signedIn() {
			t.Fatalf("%+v: %d %s", c, code, body)
		}
	}
	if code, body, _ := post("Newbie", goodPass, goodPass); code != 303 || !b.signedIn() {
		t.Fatalf("signup: %d %s", code, body)
	}
	// A person made this way is an ordinary member, with an Inbox, who can sign in again.
	r := e.formClient()
	if code, _, _ := r.login("newbie", goodPass); code != 303 {
		t.Fatal("cannot sign in after signing up")
	}
	var admin bool
	if err := rawDB.QueryRow(`SELECT is_admin FROM users WHERE username='newbie'`).Scan(&admin); err != nil || admin {
		t.Fatalf("a self-made account must not be an admin: %v %v", admin, err)
	}
	// Making accounts is throttled per address.
	for i := 0; i < 10; i++ {
		post("n"+strings.Repeat("z", i+1), goodPass, goodPass)
	}
	if code, body, _ := post("onemore", goodPass, goodPass); code != 429 || !strings.Contains(body, "Too many accounts") {
		t.Fatalf("throttle: %d %s", code, body)
	}
}

func TestChangeOwnPassword(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()
	b.login("ada", goodPass)
	other := e.formClient()
	other.login("ada", goodPass)

	change := func(cur, nw string) (int, string) {
		t.Helper()
		bodyJSON := `{"current":"` + cur + `","new":"` + nw + `"}`
		req, _ := http.NewRequest("POST", e.base+"/api/me/password", strings.NewReader(bodyJSON))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: b.cookies[auth.SessionCookie]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		for _, ck := range res.Cookies() {
			if ck.Name == auth.SessionCookie {
				b.cookies[auth.SessionCookie] = ck.Value
			}
		}
		return res.StatusCode, string(out)
	}
	if code, _ := change("wrong", "a new password!"); code != 403 {
		t.Fatalf("wrong current: %d", code)
	}
	if code, body := change(goodPass, "short"); code != 400 || !strings.Contains(body, "at least 10") {
		t.Fatalf("weak new: %d %s", code, body)
	}
	if code, _ := change(goodPass, "ada"); code != 400 {
		t.Fatalf("new is username: %d", code)
	}
	if code, _ := change(strings.Repeat("x", 300), "a new password!"); code != 403 {
		t.Fatalf("huge current: %d", code)
	}
	if code, body := change(goodPass, "a new password!"); code != 204 {
		t.Fatalf("change: %d %s", code, body)
	}
	if !b.signedIn() {
		t.Fatal("this browser should stay signed in, on a fresh session")
	}
	if other.signedIn() {
		t.Fatal("another device stayed signed in after the password changed")
	}
	if code, _, _ := e.formClient().login("ada", goodPass); code != 401 {
		t.Fatalf("old password still works: %d", code)
	}
	if code, _, _ := e.formClient().login("ada", "a new password!"); code != 303 {
		t.Fatalf("new password: %d", code)
	}
	// A malformed body.
	req, _ := http.NewRequest("POST", e.base+"/api/me/password", strings.NewReader("nope"))
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: b.cookies[auth.SessionCookie]})
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 400 {
		t.Fatalf("bad body: %d", res.StatusCode)
	}
}

func TestChangePasswordGuessesAreThrottled(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "ada", goodPass, false)
	b := e.formClient()
	b.login("ada", goodPass)
	last := 0
	for i := 0; i < 9; i++ {
		req, _ := http.NewRequest("POST", e.base+"/api/me/password", strings.NewReader(`{"current":"nope nope nope","new":"a new password!"}`))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: b.cookies[auth.SessionCookie]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		last = res.StatusCode
	}
	if last != 429 {
		t.Fatalf("expected the guesses to be throttled, got %d", last)
	}
}

func TestChangePasswordForAnAccountThatSignsInElsewhere(t *testing.T) {
	e := localEnv(t)
	p := e.signIn("oidc") // an account made by the identity provider, in a server that now also keeps local ones
	if r := p.do("POST", "/api/me/password", map[string]any{"current": "a", "new": "b"}); r.code != 404 {
		t.Fatalf("%d %s", r.code, r.body)
	}
}

func TestFirstRun(t *testing.T) {
	e := localEnv(t)
	ctx := context.Background()
	if _, err := e.auth.FirstRun(ctx, "bad name!", ""); err == nil {
		t.Fatal("an invalid ADMIN_USER was accepted")
	}
	if _, err := e.auth.FirstRun(ctx, "root", "short"); err == nil || !strings.Contains(err.Error(), "ADMIN_PASSWORD") {
		t.Fatalf("a weak ADMIN_PASSWORD was accepted: %v", err)
	}
	// With no password given: one link, which makes the first admin.
	link, err := e.auth.FirstRun(ctx, "", "")
	if err != nil || !strings.HasPrefix(link, e.base+"/auth/link/") {
		t.Fatalf("first run: %q %v", link, err)
	}
	// Run again before it is used: a fresh link, and the old one stops working.
	again, err := e.auth.FirstRun(ctx, "", "")
	if err != nil || again == link {
		t.Fatalf("second run: %q %v", again, err)
	}
	b := e.formClient()
	if code, _, _ := b.do("GET", strings.TrimPrefix(link, e.base), nil); code != 410 {
		t.Fatalf("the old setup link works: %d", code)
	}
	path := strings.TrimPrefix(again, e.base)
	tok := b.formToken(path)
	if code, _, _ := b.do("POST", "/auth/link", url.Values{"csrf": {tok}, "token": {strings.TrimPrefix(path, "/auth/link/")}, "password": {goodPass}, "confirm": {goodPass}}); code != 303 {
		t.Fatalf("setup: %d", code)
	}
	if r := e.raw(b.cookies[auth.SessionCookie], "GET", "/api/admin/users", nil); r.code != 200 {
		t.Fatalf("the first account is not an admin: %d", r.code)
	}
	// Once there is an admin, nothing more happens.
	if l, err := e.auth.FirstRun(ctx, "", ""); l != "" || err != nil {
		t.Fatalf("with an admin present: %q %v", l, err)
	}
}

// Length counts characters, so a long passphrase in a script that takes several bytes a letter can be set and used.
func TestSignInWithAPasswordOfManyMultibyteCharacters(t *testing.T) {
	e := localEnv(t)
	pass := strings.Repeat("γειά σου κόσμε ", 12) // 180 characters, 330 bytes
	if err := auth.CheckPassword(pass, "nia"); err != nil {
		t.Fatalf("refused: %v", err)
	}
	addLocal(t, "nia", pass, false)
	if code, _, _ := e.formClient().login("nia", pass); code != 303 {
		t.Fatalf("sign in with a long Greek password: %d", code)
	}
	if code, _, _ := e.formClient().login("nia", pass+"x"); code != 401 {
		t.Fatalf("a wrong password: %d", code)
	}
}

func TestFirstRunWithAPassword(t *testing.T) {
	e := localEnv(t)
	if l, err := e.auth.FirstRun(context.Background(), "Root", "a long enough password"); l != "" || err != nil {
		t.Fatalf("%q %v", l, err)
	}
	b := e.formClient()
	if code, _, _ := b.login("root", "a long enough password"); code != 303 {
		t.Fatalf("sign in as the first admin: %d", code)
	}
	if r := e.raw(b.cookies[auth.SessionCookie], "GET", "/api/admin/users", nil); r.code != 200 {
		t.Fatalf("not an admin: %d", r.code)
	}
}

func TestFirstRunAdoptsAnExistingAccountWithThatName(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "admin", "", false) // someone made it by hand, not an admin
	link, err := e.auth.FirstRun(context.Background(), "", "")
	if err != nil || link == "" {
		t.Fatalf("%q %v", link, err)
	}
}

// A server that used to sign people in through an identity provider and now keeps its own accounts can have a person
// called "admin" already. The setup must say so in a way main can act on (staying up rather than restarting for ever),
// and must not turn that person into a local admin or give them a setup link.
func TestFirstRunWhenTheNameBelongsToAnIdentityProviderAccount(t *testing.T) {
	e := localEnv(t)
	e.signIn("oidc") // an account that signs in elsewhere, named "oidc"
	link, err := e.auth.FirstRun(context.Background(), "oidc", "")
	if !errors.Is(err, auth.ErrAdminNameTaken) || link != "" {
		t.Fatalf("%q %v", link, err)
	}
	if !strings.Contains(err.Error(), "ADMIN_USER") {
		t.Fatalf("the message does not say what to change: %v", err)
	}
	if has, _ := testStore.HasLocalAdmin(context.Background()); has {
		t.Fatal("someone became the local admin")
	}
	// With a different name it works as ever.
	if link, err := e.auth.FirstRun(context.Background(), "owner", ""); err != nil || link == "" {
		t.Fatalf("%q %v", link, err)
	}
}

type recorder struct {
	h    http.Header
	code int
}

func (r *recorder) Header() http.Header         { return r.h }
func (r *recorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *recorder) WriteHeader(c int)           { r.code = c }

func mustReq(method, path string) *http.Request {
	r, _ := http.NewRequest(method, "http://x"+path, nil)
	return r
}

func newTestID() string { return "11111111-1111-4111-8111-111111111111" }

func TestLocalAdminRoutesWhenTheDatabaseFails(t *testing.T) {
	e := localEnv(t)
	admin := e.adminPerson("boss")
	kim := addLocal(t, "kim", goodPass, false)
	if _, err := rawDB.Exec(`ALTER TABLE account_links RENAME TO account_links_off`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rawDB.Exec(`ALTER TABLE IF EXISTS account_links_off RENAME TO account_links`) })
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/admin/people", map[string]any{"username": "newperson"}},
		{"POST", "/api/admin/users/" + kim.ID + "/link", nil},
	} {
		r := admin.do(c.method, c.path, c.body)
		if r.code != 500 || !strings.Contains(string(r.body), "internal error") || strings.Contains(string(r.body), "account_links") {
			t.Fatalf("%s %s: %d %s", c.method, c.path, r.code, r.body)
		}
	}
}
