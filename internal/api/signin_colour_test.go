package api

import (
	"os"
	"regexp"
	"testing"
)

// The sign-in page's button is the app's own light-mode green, which is dark enough for white text on it. (The app's
// colours are measured by web/tests/contrast.test.ts, which cannot see this page.)
func TestSignInPageUsesTheAppsGreen(t *testing.T) {
	find := func(file, pattern string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(pattern).FindSubmatch(b)
		if m == nil {
			t.Fatalf("no colour in %s", file)
		}
		return string(m[1])
	}
	app := find("../../web/src/app.css", `--accent: (#[0-9a-f]{6})`) // the first is light mode's
	if got := find("../../static/signin.html", `--btn:(#[0-9a-f]{6})`); got != app {
		t.Errorf("sign-in button is %s, the app's green is %s", got, app)
	}
}
