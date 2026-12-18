package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The API reference page (Swagger UI) is for signed-in people only, serves everything from this site under a strict
// content-security policy, and is the vendored library unchanged.

func TestAPIReferenceNeedsASignedInPerson(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	key := sam.mintKey("docs", "write").Token

	for _, p := range []string{"/api/docs", "/api/docs/docs.js", "/api/docs/swagger-ui-bundle.js"} {
		// nobody: sent to sign in, and brought back to the page asked for
		r := e.raw("", "GET", p, nil)
		if r.code != http.StatusFound || r.h.Get("Location") != "/auth/login?return="+strings.ReplaceAll(p, "/", "%2F") {
			t.Errorf("%s with nobody signed in: %d -> %q", p, r.code, r.h.Get("Location"))
		}
		if strings.Contains(string(r.body), "SwaggerUIBundle") {
			t.Errorf("%s gave the viewer away to nobody", p)
		}
		// a bad or ended session is the same as none
		if r := e.raw("not-a-session", "GET", p, nil); r.code != http.StatusFound {
			t.Errorf("%s with a bad session: %d", p, r.code)
		}
		// an API key is not a person signed in: it opens nothing here
		if r := e.raw("", "GET", p, nil, "Authorization", "Bearer "+key); r.code != http.StatusFound {
			t.Errorf("%s with only an API key: %d", p, r.code)
		}
		if r := sam.do("GET", p, nil); r.code != 200 {
			t.Errorf("%s signed in: %d", p, r.code)
		}
	}
	// the description it reads stays public: the todone tool and every client fetch it with no credentials
	if r := e.raw("", "GET", "/api/v1/openapi.json", nil); r.code != 200 {
		t.Errorf("the description: %d", r.code)
	}
	// nothing can be changed through it
	if r := sam.do("POST", "/api/docs", nil); r.code == 200 || r.code == 302 {
		t.Errorf("POST: %d", r.code)
	}
}

func TestAPIReferencePageIsStrictAndSelfContained(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	page := sam.do("GET", "/api/docs", nil)
	if page.code != 200 || !strings.HasPrefix(page.h.Get("Content-Type"), "text/html") {
		t.Fatalf("page: %d %q", page.code, page.h.Get("Content-Type"))
	}
	csp := page.h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "connect-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("policy lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-eval") || regexp.MustCompile(`script-src[^;]*unsafe-inline`).MatchString(csp) || regexp.MustCompile(`https?:`).MatchString(csp) {
		t.Errorf("policy is too loose: %s", csp)
	}
	if !strings.Contains(page.h.Get("Cache-Control"), "private") {
		t.Errorf("a signed-in page must not be kept by a shared cache: %q", page.h.Get("Cache-Control"))
	}
	html := string(page.body)
	// no inline script (the policy would refuse it), and nothing fetched from anywhere else
	for _, tag := range regexp.MustCompile(`<script[^>]*>`).FindAllString(html, -1) {
		if !strings.Contains(tag, " src=") {
			t.Errorf("the page has an inline script: %s", tag)
		}
	}
	refs := regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(html, -1)
	seen := 0
	for _, m := range refs {
		if m[1] == "/" {
			continue // the way back to the app
		}
		if !strings.HasPrefix(m[1], "/api/docs/") {
			t.Errorf("the page loads %q from outside its own files", m[1])
			continue
		}
		seen++
		r := sam.do("GET", m[1], nil)
		if r.code != 200 || len(r.body) == 0 {
			t.Errorf("%s: %d", m[1], r.code)
		}
		if r.h.Get("Content-Security-Policy") != csp {
			t.Errorf("%s has a different policy", m[1])
		}
		wantType := map[string]string{".js": "javascript", ".css": "text/css", ".png": "image/png"}[m[1][strings.LastIndex(m[1], "."):]]
		if !strings.Contains(r.h.Get("Content-Type"), wantType) {
			t.Errorf("%s is served as %q", m[1], r.h.Get("Content-Type"))
		}
	}
	if seen < 4 {
		t.Errorf("only %d files referenced", seen)
	}
	// it reads the description this server publishes, and sends no cookie with the calls it tries
	js := sam.do("GET", "/api/docs/docs.js", nil)
	for _, want := range []string{"/api/v1/openapi.json", "credentials = 'omit'", "persistAuthorization: false"} {
		if !strings.Contains(string(js.body), want) {
			t.Errorf("docs.js does not set %q", want)
		}
	}
}

func TestAPIReferenceServesOnlyItsOwnFiles(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	for _, p := range []string{"/api/docs/LICENSE", "/api/docs/NOTICE", "/api/docs/index.html", "/api/docs/nothing.js",
		"/api/docs/..%2Fapi.go", "/api/docs/%2e%2e/apidocs.go", "/api/docs/docs.js/extra", "/api/docs/swagger-ui-bundle.js.map"} {
		if r := sam.do("GET", p, nil); r.code != 404 {
			t.Errorf("%s: %d, want 404", p, r.code)
		}
	}
}

// The viewer is Swagger UI exactly as published (npm swagger-ui-dist 5.36.0, Apache-2.0): a changed file would be
// code nobody reviewed running with a person's key. Updating it means replacing the files and these two sums.
func TestAPIReferenceIsTheVendoredLibraryUnchanged(t *testing.T) {
	for file, want := range map[string]string{
		"apidocs/swagger-ui-bundle.js": "b164c5a22535e40dae08c00271674a67e437ec195098c55fcedf8ffac7ac3c88",
		"apidocs/swagger-ui.css":       "7eb9f5a125e4bc9b3f0b71869b66d1a3d7c501f972f53d44ef91c2ae6c5bda5e",
	} {
		b, err := fs.ReadFile(apidocsFS, file)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s was changed", file)
		}
	}
	for _, f := range []string{"apidocs/LICENSE", "apidocs/NOTICE"} {
		if b, err := fs.ReadFile(apidocsFS, f); err != nil || len(b) == 0 {
			t.Errorf("%s is missing: the licence must travel with the code", f)
		}
	}
}
