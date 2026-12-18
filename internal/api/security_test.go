package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/auth"
)

func TestHTTPSSitesTellBrowsersNeverToDowngrade(t *testing.T) {
	if testStore == nil {
		t.Skip("no test database configured")
	}
	a, err := auth.New(auth.Config{Issuer: "http://127.0.0.1:1", ClientID: "x", ClientSecret: "y", BaseURL: "https://todone.example"}, testStore)
	if err != nil {
		t.Fatal(err)
	}
	srv, _ := New(testStore, a, "https://todone.example")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	h := rec.Header()
	if !strings.Contains(h.Get("Strict-Transport-Security"), "max-age=") {
		t.Errorf("no HSTS on an https site: %q", h.Get("Strict-Transport-Security"))
	}
	if strings.Contains(strings.ToLower(h.Get("Strict-Transport-Security")), "includesubdomains") {
		t.Error("HSTS must not cover sibling subdomains, some of which are plain http on the LAN")
	}
	for _, name := range []string{"Cross-Origin-Opener-Policy", "Permissions-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
		if h.Get(name) == "" {
			t.Errorf("missing %s", name)
		}
	}
	// The microphone must be usable by the app itself (add by voice); an empty `microphone=()` blocks it even
	// when the person has allowed it in the browser. Everything the app does not use stays off.
	pp := h.Get("Permissions-Policy")
	if !strings.Contains(pp, "microphone=(self)") {
		t.Errorf("the page must be allowed to use the microphone: %q", pp)
	}
	for _, off := range []string{"camera=()", "geolocation=()", "payment=()", "usb=()"} {
		if !strings.Contains(pp, off) {
			t.Errorf("%s should stay off: %q", off, pp)
		}
	}

	// A plain-http development server must not send HSTS (it would pin localhost).
	plain := newEnv(t)
	if r := plain.raw("", "GET", "/healthz", nil); r.h.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS sent over plain http")
	}
}

func TestTheOAuthErrorIsNotEchoedBackIntoThePage(t *testing.T) {
	e := newEnv(t)
	b := newBrowser()
	res := b.status(t, e.base+"/auth/callback?error="+"%3Cscript%3Ealert(1)%3C/script%3E%20Call%20support%20on%20555-0100")
	if res != 400 {
		t.Fatalf("status %d", res)
	}
	r := e.raw("", "GET", "/auth/callback?error=%3Cb%3Ex%3C%2Fb%3E+Call+555-0100", nil)
	if strings.Contains(string(r.body), "<b>") || strings.Contains(string(r.body), "555-0100") {
		t.Fatalf("attacker-chosen text was shown to the person: %q", r.body)
	}
	// A standard OAuth code is still explained.
	r = e.raw("", "GET", "/auth/callback?error=access_denied", nil)
	if !strings.Contains(string(r.body), "access_denied") {
		t.Fatalf("a real error code is no longer reported: %q", r.body)
	}
}

// A flood of sign-ins that are started and left must neither grow the table without end nor stop a real person.
func TestAFloodOfSignInStartsDoesNotKeepAnyoneOut(t *testing.T) {
	idp := newFakeIDP(t)
	idp.groups = []string{"App-ToDone"}
	e := newEnv(t, envOpts{auth: func(c *auth.Config) { c.Issuer = idp.srv.URL; c.MaxPendingLogins = 3 }})
	first := e.raw("", "GET", "/auth/login", nil)
	for i := 0; i < 10; i++ {
		if r := e.raw("", "GET", "/auth/login", nil); r.code != http.StatusFound {
			t.Fatalf("start %d: %d", i, r.code)
		}
	}
	if first.code != http.StatusFound {
		t.Fatalf("first: %d", first.code)
	}
	if n := e.auth.PendingLogins(); n > 3 {
		t.Fatalf("%d unfinished sign-ins are held, limit 3", n)
	}
	b := newBrowser()
	if cb, dest := b.signIn(t, e.base, ""); cb.StatusCode != 302 || dest != "/" {
		t.Fatalf("a real sign-in during the flood: %d -> %q", cb.StatusCode, dest)
	}
}

func TestAnAdminDemotedInLDAPLosesAdminWithoutWaitingAYear(t *testing.T) {
	// Sessions last a year, but admin power is only believed for a short time
	// after the sign-in that checked the person's group.
	e := newEnv(t)
	testStore.SetAdminFresh(time.Hour)
	t.Cleanup(func() { testStore.SetAdminFresh(0) })
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })

	sam := e.signInAdmin("sam")
	if r := sam.do("GET", "/api/admin/users", nil); r.code != 200 {
		t.Fatalf("a fresh admin session: %d", r.code)
	}
	now = now.Add(2 * time.Hour)
	if r := sam.do("GET", "/api/admin/users", nil); r.code != 403 {
		t.Fatalf("an old session is still treated as admin: %d", r.code)
	}
	var me struct {
		IsAdmin     bool `json:"isAdmin"`
		AdminLapsed bool `json:"adminLapsed"`
	}
	sam.do("GET", "/api/me", nil).json(t, &me)
	if me.IsAdmin {
		t.Error("/api/me still says admin, so the UI would show screens that now refuse")
	}
	if !me.AdminLapsed {
		t.Error("/api/me must say the admin power lapsed, so the app keeps offering the admin page and asks for a new sign-in")
	}
	if r := sam.do("GET", "/api/people", nil); r.code != 200 {
		t.Fatalf("ordinary use must carry on: %d", r.code)
	}
}

func TestOpenStreamsEndWhenTheSessionDoes(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPingInterval(50 * time.Millisecond)
	sam, kim := e.signInAdmin("sam"), e.signIn("kim")
	ks := kim.stream(t)
	if ks.waitFor("event: hello", 2*time.Second) == "" {
		t.Fatal("no hello")
	}
	if r := sam.do("POST", "/api/admin/users/"+kim.user.ID+"/revoke", nil); r.code != 204 {
		t.Fatalf("revoke: %d", r.code)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-ks.lines:
			if !ok {
				goto closed
			}
		case <-deadline:
			t.Fatal("a revoked person's live stream kept running")
		}
	}
closed:

	// Signing out ends the stream too.
	lee := e.signIn("lee")
	ls := lee.stream(t)
	ls.waitFor("event: hello", 2*time.Second)
	lee.do("POST", "/auth/logout", nil)
	deadline = time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-ls.lines:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("a signed-out stream kept running")
		}
	}
}

var _ = io.EOF
