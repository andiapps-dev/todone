package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"todone-web-api/internal/auth"
)

// breakTable renames a table out of the way until the test ends, so every query against it fails the
// way it would if the database were unreachable, while the rest of the schema keeps working.
func breakTable(t *testing.T, name string) (restore func()) {
	t.Helper()
	if _, err := rawDB.Exec(`ALTER TABLE ` + name + ` RENAME TO ` + name + `_off`); err != nil {
		t.Fatalf("breaking %s: %v", name, err)
	}
	done := false
	restore = func() {
		if !done {
			rawDB.Exec(`ALTER TABLE IF EXISTS ` + name + `_off RENAME TO ` + name)
			done = true
		}
	}
	t.Cleanup(restore)
	return restore
}

// walk runs the sign-in as far as the callback and returns the callback's status and page text.
func walk(t *testing.T, b *browser, base string, beforeCallback func()) (int, string) {
	t.Helper()
	r1 := b.get(t, base+"/auth/login")
	r2 := b.get(t, r1.Header.Get("Location"))
	if beforeCallback != nil {
		beforeCallback()
	}
	res, err := b.c.Get(r2.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// Every way the identity provider can misbehave ends in a plain refusal page: never a session, never a
// crash, and never a half-made account.
func TestSignInFailuresAreRefusedCleanly(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(f *fakeIDP)
		before  func(f *fakeIDP) // between the provider's redirect and our callback
		wantMsg string
	}{
		{"the token exchange is rejected", nil, func(f *fakeIDP) { f.secret = "changed-on-the-provider" }, "Sign-in failed."},
		{"no identity token comes back", func(f *fakeIDP) { f.noIDToken = true }, nil, "no identity returned"},
		{"the identity token has an unreadable username", func(f *fakeIDP) {
			f.claims = func(c map[string]any) { c["preferred_username"] = 5 }
		}, nil, "identity could not be read"},
		{"the profile endpoint returns something unreadable", func(f *fakeIDP) {
			f.profileInUserinfoOnly = true
			f.userinfo = func(c map[string]any) { c["preferred_username"] = 5 }
		}, nil, "could not read your profile"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, idp := idpEnv(t)
			if c.setup != nil {
				c.setup(idp)
			}
			b := newBrowser()
			code, body := walk(t, b, e.base, func() {
				if c.before != nil {
					c.before(idp)
				}
			})
			if code < 400 || !strings.Contains(body, c.wantMsg) {
				t.Fatalf("callback answered %d %q, want a refusal containing %q", code, body, c.wantMsg)
			}
			if code := b.status(t, e.base+"/api/me"); code != 401 {
				t.Fatalf("the person ended up signed in after a failed sign-in: /api/me %d", code)
			}
			var n int
			rawDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
			if n != 0 {
				t.Fatalf("a failed sign-in left %d user rows behind", n)
			}
		})
	}
}

func TestSignInWhenOurOwnDatabaseFails(t *testing.T) {
	t.Run("the account cannot be saved", func(t *testing.T) {
		e, _ := idpEnv(t)
		b := newBrowser()
		code, body := walk(t, b, e.base, func() { breakTable(t, "users") })
		if code != 500 || !strings.Contains(body, "Could not create your account") {
			t.Fatalf("%d %q", code, body)
		}
	})
	t.Run("the session cannot be saved", func(t *testing.T) {
		e, _ := idpEnv(t)
		b := newBrowser()
		code, body := walk(t, b, e.base, func() { breakTable(t, "sessions") })
		if code != 500 || !strings.Contains(body, "Could not start your session") {
			t.Fatalf("%d %q", code, body)
		}
		for _, c := range b.c.Jar.Cookies(mustURL(t, e.base)) {
			if c.Name == auth.SessionCookie {
				t.Fatal("a session cookie was set although the session could not be stored")
			}
		}
	})
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestLookupFailuresAreServerErrorsNotSignOuts(t *testing.T) {
	// A database hiccup must not look like "you are signed out": that would throw people off the app and
	// make the sync engine discard its place. It is a 500, which the client retries.
	t.Run("session lookup", func(t *testing.T) {
		e := newEnv(t)
		sam := e.signIn("sam")
		breakTable(t, "sessions")
		res := sam.do("GET", "/api/me", nil)
		if res.code != http.StatusInternalServerError || !strings.Contains(string(res.body), "internal error") {
			t.Fatalf("%d %s", res.code, res.body)
		}
	})
	t.Run("token lookup", func(t *testing.T) {
		e := newEnv(t)
		sam := e.signIn("sam")
		tok := sam.mintToken("ext")
		breakTable(t, "api_tokens")
		res := e.bearer(tok, "GET", "/api/capture/targets", nil)
		if res.code != http.StatusInternalServerError || !strings.Contains(string(res.body), "internal error") {
			t.Fatalf("%d %s", res.code, res.body)
		}
	})
}

func TestAuthRefusesABadBaseURLAndAnEmptyTokenIsNotValid(t *testing.T) {
	e := newEnv(t)
	if _, err := auth.New(auth.Config{Issuer: "http://x", ClientID: "c", ClientSecret: "s", BaseURL: "not a url"}, testStore); err == nil {
		t.Error("auth.New accepted a base URL that is not an absolute http(s) address")
	}
	if e.auth.StillValid(context.Background(), "") {
		t.Error("an empty token counts as a valid session")
	}
}
