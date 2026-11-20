package api

import (
	"strings"
	"testing"
	"testing/fstest"
)

func appFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":             {Data: []byte("<html>the app</html>")},
		"sw.js":                  {Data: []byte("// sw")},
		"manifest.webmanifest":   {Data: []byte("{}")},
		"assets/index-abc123.js": {Data: []byte("console.log(1)")},
		"icons/icon-192.png":     {Data: []byte("png")},
	}
}

func appEnv(t *testing.T) *env {
	e := newEnv(t)
	e.srv.SetPages(fstest.MapFS{"signin.html": {Data: []byte("signin page")}})
	e.srv.SetApp(appFS())
	e.ts.Config.Handler = e.srv.Handler()
	return e
}

func TestAppIsServedAtTheRootWithSafeCaching(t *testing.T) {
	e := appEnv(t)
	cases := []struct {
		path, wantBody, cache string
	}{
		{"/", "the app", "no-cache"},
		{"/index.html", "", ""}, // ServeFile redirects to /
		{"/sw.js", "// sw", "no-cache"},
		{"/manifest.webmanifest", "{}", "no-cache"},
		{"/assets/index-abc123.js", "console.log", "immutable"},
		{"/icons/icon-192.png", "png", "max-age=3600"},
	}
	for _, c := range cases {
		r := e.raw("", "GET", c.path, nil)
		if c.wantBody == "" {
			continue
		}
		if r.code != 200 || !strings.Contains(string(r.body), c.wantBody) {
			t.Errorf("%s: %d %q", c.path, r.code, r.body)
		}
		if !strings.Contains(r.h.Get("Cache-Control"), c.cache) {
			t.Errorf("%s: Cache-Control %q, want it to contain %q", c.path, r.h.Get("Cache-Control"), c.cache)
		}
	}
	if r := e.raw("", "GET", "/manifest.webmanifest", nil); !strings.HasPrefix(r.h.Get("Content-Type"), "application/manifest+json") {
		t.Errorf("manifest content-type %q", r.h.Get("Content-Type"))
	}
	if r := e.raw("", "GET", "/sw.js", nil); r.h.Get("Service-Worker-Allowed") != "/" {
		t.Error("service worker scope header missing")
	}
	csp := e.raw("", "GET", "/", nil).h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "worker-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
}

func TestAppRouteDoesNotShadowTheAPI(t *testing.T) {
	e := appEnv(t)
	// Specific routes still win over the app's catch-all.
	if r := e.raw("", "GET", "/api/me", nil); r.code != 401 || !strings.HasPrefix(r.h.Get("Content-Type"), "application/json") {
		t.Errorf("/api/me: %d %s", r.code, r.h.Get("Content-Type"))
	}
	if r := e.raw("", "GET", "/api/does-not-exist", nil); r.code != 404 || !strings.HasPrefix(r.h.Get("Content-Type"), "application/json") {
		t.Errorf("unknown api path: %d %s (must be a JSON 404, never the app)", r.code, r.h.Get("Content-Type"))
	}
	if r := e.raw("", "GET", "/signin", nil); !strings.Contains(string(r.body), "signin page") {
		t.Errorf("/signin: %q", r.body)
	}
	if r := e.raw("", "GET", "/healthz", nil); r.code != 200 {
		t.Errorf("/healthz: %d", r.code)
	}
	if r := e.raw("", "GET", "/auth/callback", nil); r.code != 400 {
		t.Errorf("/auth/callback: %d", r.code)
	}
	// The app only answers GET.
	if r := e.raw("", "POST", "/", map[string]string{}); r.code != 405 {
		t.Errorf("POST /: %d, want 405", r.code)
	}
	// Missing files are a plain 404, and path tricks cannot escape the app dir.
	for _, p := range []string{"/nope.js", "/assets/", "/../etc/passwd", "/assets/../../x"} {
		if r := e.raw("", "GET", p, nil); r.code == 200 {
			t.Errorf("%s served with 200", p)
		}
	}
}

func TestWithoutABuiltAppRootStillRedirects(t *testing.T) {
	e := newEnv(t)
	e.srv.SetPages(fstest.MapFS{"signin.html": {Data: []byte("x")}})
	e.srv.SetApp(fstest.MapFS{}) // empty: not built
	e.ts.Config.Handler = e.srv.Handler()
	if r := e.raw("", "GET", "/", nil); r.code != 302 || r.h.Get("Location") != "/signin" {
		t.Fatalf("/ -> %d %q", r.code, r.h.Get("Location"))
	}
}
