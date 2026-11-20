package api

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSigninPageIsPublicAndLockedDown(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPages(fstest.MapFS{"signin.html": {Data: []byte("<html>Sign in with Authelia</html>")}})
	e.ts.Config.Handler = e.srv.Handler() // re-register routes now that pages exist
	var _ fs.FS = fstest.MapFS{}

	r := e.raw("", "GET", "/signin", nil) // no session: the page is how you sign in
	if r.code != 200 || !strings.Contains(string(r.body), "Sign in") {
		t.Fatalf("/signin: %d", r.code)
	}
	if ct := r.h.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content-type %q", ct)
	}
	csp := r.h.Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}
	if r.h.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
}

func TestRootLeadsToTheSigninPage(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPages(fstest.MapFS{"signin.html": {Data: []byte("x")}})
	e.ts.Config.Handler = e.srv.Handler()
	r := e.raw("", "GET", "/", nil)
	if r.code != 302 || r.h.Get("Location") != "/signin" {
		t.Fatalf("/ -> %d %q", r.code, r.h.Get("Location"))
	}
	// Only the exact root: unknown paths are still 404, not swallowed by the redirect.
	if r := e.raw("", "GET", "/nope", nil); r.code != 404 {
		t.Fatalf("/nope -> %d", r.code)
	}
}
