package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"todone-web-api/internal/auth"
)

// A clock the test moves forward a day at a time.
func movingClock(t *testing.T) (day func(n int)) {
	t.Helper()
	now := time.Now()
	testStore.SetClock(func() time.Time { return now })
	t.Cleanup(func() { testStore.SetClock(time.Now); testStore.SetSessionMaxAge(0); testStore.SetTokenIdle(0) })
	return func(n int) { now = now.Add(time.Duration(n) * 24 * time.Hour) }
}

func TestASessionInUseOutlivesTheIdleLimitAndAnUnusedOneEnds(t *testing.T) {
	e, _ := gatedEnv(t, "App-ToDone") // the default idle limit, 60 days
	days := movingClock(t)
	b := newBrowser()
	b.signIn(t, e.base, "")
	// Used every 50 days for well over a year, with no hard limit.
	for i := 1; i <= 10; i++ {
		days(50)
		if code, _ := me(t, b, e.base); code != 200 {
			t.Fatalf("a session in use ended on day %d: %d", i*50, code)
		}
	}
	days(61)
	if code, _ := me(t, b, e.base); code != 401 {
		t.Fatalf("a session unused for 61 days still works: %d", code)
	}
}

// Sessions made before the limit was shortened carry an expiry a year ahead.
func TestAnOldLongSessionEndsByTodaysIdleLimit(t *testing.T) {
	e, _ := gatedEnv(t, "App-ToDone")
	movingClock(t)
	for _, c := range []struct {
		idle string
		want int
	}{{"59 days", 200}, {"61 days", 401}} {
		b := newBrowser()
		b.signIn(t, e.base, "")
		if _, err := rawDB.Exec(`UPDATE sessions SET last_seen = now() - $1::interval, expires_at = now() + interval '300 days'`, c.idle); err != nil {
			t.Fatal(err)
		}
		if code, _ := me(t, b, e.base); code != c.want {
			t.Errorf("unused for %s: %d, want %d", c.idle, code, c.want)
		}
	}
}

func TestStartingTheAppRenewsTheCookie(t *testing.T) {
	e, _ := gatedEnv(t, "App-ToDone")
	b := newBrowser()
	cb, _ := b.signIn(t, e.base, "")
	cookie := func(res *http.Response) *http.Cookie {
		for _, c := range res.Cookies() {
			if c.Name == auth.SessionCookie {
				return c
			}
		}
		return nil
	}
	first := cookie(cb)
	res, err := b.c.Get(e.base + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	again := cookie(res)
	want := int((400 * 24 * time.Hour).Seconds())
	if first == nil || again == nil || first.MaxAge != want || again.MaxAge != want {
		t.Fatalf("cookie at sign-in %+v, at start %+v", first, again)
	}
	if again.Value != first.Value || !again.HttpOnly || !again.Secure && first.Secure || again.SameSite != http.SameSiteLaxMode {
		t.Fatalf("the renewed cookie differs: %+v", again)
	}
}

func TestASignedOutBrowserIsNotGivenACookie(t *testing.T) {
	e := newEnv(t)
	if r := e.raw("", "GET", "/api/me", nil); r.code != 401 || r.h.Get("Set-Cookie") != "" {
		t.Fatalf("%d %q", r.code, r.h.Get("Set-Cookie"))
	}
}

func TestAnUnusedConnectionCodeStopsWorking(t *testing.T) {
	e := newEnv(t)
	days := movingClock(t)
	testStore.SetTokenIdle(90 * 24 * time.Hour)
	sam := e.signIn("sam")
	used, idle := sam.mintToken("phone"), sam.mintToken("old laptop")
	works := func(tok string) int { return e.bearer(tok, "GET", "/api/capture/targets", nil).code }
	for i := 0; i < 4; i++ { // used every 80 days, for most of a year
		days(80)
		if code := works(used); code != 200 {
			t.Fatalf("a code in use stopped on round %d: %d", i, code)
		}
	}
	if code := works(idle); code != 401 {
		t.Fatalf("a code unused for 320 days still works: %d", code)
	}
	days(91)
	if n, err := testStore.PurgeTokens(context.Background()); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	var left int
	if err := rawDB.QueryRow(`SELECT count(*) FROM api_tokens`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d codes left, %v", left, err)
	}
}

func TestWithNoLimitCodesNeverRunOut(t *testing.T) {
	e := newEnv(t)
	days := movingClock(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("phone")
	days(1000)
	if n, err := testStore.PurgeTokens(context.Background()); err != nil || n != 0 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if code := e.bearer(tok, "GET", "/api/capture/targets", nil).code; code != 200 {
		t.Fatalf("%d", code)
	}
}
