package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"testing/fstest"
	"todone-web-api/internal/version"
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

func TestTheShareSheetOpensTheApp(t *testing.T) {
	// Android opens the installed app at /share?title=..&url=.. ; that must be the
	// app shell, not a 404, and sharing must not change what other paths do.
	e := appEnv(t)
	r := e.raw("", "GET", "/share?title=x&url=https%3A%2F%2Fexample.com", nil)
	if r.code != 200 || !strings.Contains(string(r.body), "the app") {
		t.Fatalf("/share: %d %q", r.code, r.body)
	}
	if r := e.raw("", "GET", "/nope", nil); r.code != 404 {
		t.Fatalf("an unknown path should still be 404, got %d", r.code)
	}
}

func TestTheExtensionIsDownloadableFromTheApp(t *testing.T) {
	e := newEnv(t)
	app := appFS()
	app["extension/manifest.json"] = &fstest.MapFile{Data: []byte(`{"version":"1.2.3"}`)}
	app["extension/popup.js"] = &fstest.MapFile{Data: []byte("// popup")}
	app["extension/icons/icon-16.png"] = &fstest.MapFile{Data: []byte("png")}
	e.srv.SetApp(app)
	e.ts.Config.Handler = e.srv.Handler()

	// The files are plain static files too (the popup checks manifest.json for updates).
	if r := e.raw("", "GET", "/extension/manifest.json", nil); r.code != 200 || !strings.Contains(string(r.body), "1.2.3") {
		t.Fatalf("manifest: %d %s", r.code, r.body)
	}
	r := e.raw("", "GET", "/extension.zip", nil)
	if r.code != 200 || r.h.Get("Content-Type") != "application/zip" || !strings.Contains(r.h.Get("Content-Disposition"), "todone-extension.zip") {
		t.Fatalf("zip: %d %q %q", r.code, r.h.Get("Content-Type"), r.h.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	for _, want := range []string{"todone-extension/manifest.json", "todone-extension/popup.js", "todone-extension/icons/icon-16.png"} {
		if _, ok := got[want]; !ok {
			t.Errorf("zip lacks %s (has %v)", want, keys(got))
		}
	}
	var cfg struct{ Server string }
	if err := json.Unmarshal([]byte(got["todone-extension/config.json"]), &cfg); err != nil || cfg.Server != e.base {
		t.Fatalf("config.json = %q (want this server's address %q): %v", got["todone-extension/config.json"], e.base, err)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The server's release number is told to signed-in people only (the web app's menu shows it).
func TestVersionIsForSignedInPeopleOnly(t *testing.T) {
	e := newEnv(t)
	if r := e.raw("", "GET", "/api/version", nil); r.code != 401 {
		t.Errorf("/api/version without a session: %d, want 401", r.code)
	}
	var v struct {
		Version string `json:"version"`
	}
	e.signIn("kim").do("GET", "/api/version", nil).json(t, &v)
	if v.Version != version.Version {
		t.Errorf("/api/version says %q, want %q", v.Version, version.Version)
	}
}

// The dev instance is the same app under its own name with red icons; production is untouched by any of it.
func devAppFS() fstest.MapFS {
	app := appFS()
	app["index.html"] = &fstest.MapFile{Data: []byte(`<html lang="en"><head><title>ToDone</title><meta name="apple-mobile-web-app-title" content="ToDone" /></head><body>the app</body></html>`)}
	app["manifest.webmanifest"] = &fstest.MapFile{Data: []byte(`{"name":"ToDone","short_name":"ToDone","scope":"/"}`)}
	app["icons/dev/icon-192.png"] = &fstest.MapFile{Data: []byte("red png")}
	app["icons/badge-96.png"] = &fstest.MapFile{Data: []byte("badge")}
	return app
}

func TestDevIsServedUnderItsOwnNameWithRedIcons(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(devAppFS())
	e.srv.SetDev(true)
	e.ts.Config.Handler = e.srv.Handler()

	r := e.raw("", "GET", "/", nil)
	if r.code != 200 || !strings.Contains(string(r.body), `data-env="dev"`) || !strings.Contains(string(r.body), "<title>ToDone Dev</title>") {
		t.Fatalf("index: %d %s", r.code, r.body)
	}
	if r.h.Get("Cache-Control") != "no-cache" || !strings.HasPrefix(r.h.Get("Content-Type"), "text/html") {
		t.Fatalf("index headers: %v", r.h)
	}
	if r := e.raw("", "GET", "/share?url=x", nil); !strings.Contains(string(r.body), `data-env="dev"`) {
		t.Fatalf("the share entry point must be marked too: %s", r.body)
	}
	m := e.raw("", "GET", "/manifest.webmanifest", nil)
	if m.code != 200 || !strings.Contains(string(m.body), `"ToDone Dev"`) || m.h.Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %d %s %q", m.code, m.body, m.h.Get("Content-Type"))
	}
	if r := e.raw("", "GET", "/icons/icon-192.png", nil); string(r.body) != "red png" {
		t.Fatalf("icon: %q", r.body)
	}
	if r := e.raw("", "GET", "/icons/badge-96.png", nil); string(r.body) != "badge" { // no red version: unchanged
		t.Fatalf("badge: %q", r.body)
	}
}

func TestProductionIsServedExactlyAsBuilt(t *testing.T) {
	e := newEnv(t)
	e.srv.SetApp(devAppFS())
	e.ts.Config.Handler = e.srv.Handler()

	if r := e.raw("", "GET", "/", nil); strings.Contains(string(r.body), "data-env") || strings.Contains(string(r.body), "Dev") {
		t.Fatalf("production index changed: %s", r.body)
	}
	if r := e.raw("", "GET", "/manifest.webmanifest", nil); strings.Contains(string(r.body), "Dev") {
		t.Fatalf("production manifest changed: %s", r.body)
	}
	if r := e.raw("", "GET", "/icons/icon-192.png", nil); string(r.body) != "png" {
		t.Fatalf("production icon changed: %q", r.body)
	}
}

// Both instances hand out a browser extension; the dev one has to look different in the toolbar, or two saved
// connections to two servers are easy to mix up.
func extensionZipOf(t *testing.T, e *env) map[string]string {
	t.Helper()
	app := appFS()
	app["extension/manifest.json"] = &fstest.MapFile{Data: []byte(`{"name":"ToDone: save this page","version":"1.3.0","action":{"default_title":"Save this page to ToDone"}}`)}
	app["extension/icons/icon-16.png"] = &fstest.MapFile{Data: []byte("green 16")}
	app["extension/icons/icon-32.png"] = &fstest.MapFile{Data: []byte("green 32")}
	app["extension/icons/dev/icon-16.png"] = &fstest.MapFile{Data: []byte("red 16")}
	e.srv.SetApp(app)
	e.ts.Config.Handler = e.srv.Handler()
	r := e.raw("", "GET", "/extension.zip", nil)
	if r.code != 200 {
		t.Fatalf("zip: %d", r.code)
	}
	want := "todone-extension.zip"
	if e.srv.dev {
		want = "todone-extension-dev.zip"
	}
	if !strings.Contains(r.h.Get("Content-Disposition"), want) {
		t.Fatalf("the download is called %q, want %s", r.h.Get("Content-Disposition"), want)
	}
	zr, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	return got
}

func TestTheDevExtensionWearsTheRedTickAndItsOwnName(t *testing.T) {
	e := newEnv(t)
	e.srv.SetDev(true)
	got := extensionZipOf(t, e)
	for name := range got {
		if !strings.HasPrefix(name, "todone-extension-dev/") {
			t.Errorf("%s is outside the dev folder: unzipped beside production's it would overwrite it", name)
		}
	}
	if got["todone-extension-dev/icons/icon-16.png"] != "red 16" {
		t.Errorf("the toolbar icon is %q, want the red one", got["todone-extension-dev/icons/icon-16.png"])
	}
	if got["todone-extension-dev/icons/icon-32.png"] != "green 32" {
		t.Errorf("an icon with no red copy must stay as it is, got %q", got["todone-extension-dev/icons/icon-32.png"])
	}
	if _, ok := got["todone-extension-dev/icons/dev/icon-16.png"]; ok {
		t.Error("the red copies are shipped a second time, as well as in place of the normal ones")
	}
	var m struct {
		Name   string
		Action struct {
			Title string `json:"default_title"`
		}
		Version string
	}
	if err := json.Unmarshal([]byte(got["todone-extension-dev/manifest.json"]), &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "ToDone Dev: save this page" || m.Action.Title != "Save this page to ToDone Dev" || m.Version != "1.3.0" {
		t.Errorf("manifest: %+v", m)
	}
}

func TestTheProductionExtensionIsUntouched(t *testing.T) {
	e := newEnv(t)
	got := extensionZipOf(t, e)
	if got["todone-extension/icons/icon-16.png"] != "green 16" || !strings.Contains(got["todone-extension/manifest.json"], `"ToDone: save this page"`) {
		t.Errorf("production's extension was changed: %q / %s", got["todone-extension/icons/icon-16.png"], got["todone-extension/manifest.json"])
	}
}
