package api

import (
	"strconv"
	"testing"
	"time"
)

func TestOnePersonsFloodIsSlowedAndNobodyElses(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.srv.SetWriteLimit(5, 1, func() time.Time { return now })
	sam, kim := e.signIn("sam"), e.signIn("kim")
	post := func(who *person) resp {
		return who.do("POST", "/api/sync/pull", map[string]any{"cursors": map[string]int{}})
	}
	for i := 0; i < 5; i++ {
		if r := post(sam); r.code != 200 {
			t.Fatalf("request %d of the burst: %d", i+1, r.code)
		}
	}
	r := post(sam)
	if r.code != 429 {
		t.Fatalf("past the burst: %d", r.code)
	}
	if s, err := strconv.Atoi(r.h.Get("Retry-After")); err != nil || s < 1 {
		t.Fatalf("Retry-After %q", r.h.Get("Retry-After"))
	}
	if r := post(kim); r.code != 200 {
		t.Fatalf("someone else was slowed too: %d", r.code)
	}
	// Reading with GET is not counted.
	if r := sam.do("GET", "/api/me", nil); r.code != 200 {
		t.Fatalf("a GET while limited: %d", r.code)
	}
	now = now.Add(2 * time.Second)
	for i, want := range []int{200, 200, 429} {
		if r := post(sam); r.code != want {
			t.Fatalf("after two seconds, request %d: %d, want %d", i+1, r.code, want)
		}
	}
	now = now.Add(time.Hour) // the allowance never grows past the burst
	for i := 0; i < 5; i++ {
		post(sam)
	}
	if r := post(sam); r.code != 429 {
		t.Fatalf("an idle hour saved up more than the burst: %d", r.code)
	}
}

func TestAConnectionCodeSharesItsOwnersAllowance(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("phone")
	now := time.Now()
	e.srv.SetWriteLimit(2, 1, func() time.Time { return now })
	say := func() int {
		return e.bearer(tok, "POST", "/api/capture/say", map[string]any{"text": "add milk to shopping"}).code
	}
	say()
	say()
	if code := say(); code != 429 {
		t.Fatalf("a code past the burst: %d", code)
	}
}

// Without signing in there is nobody to count: those requests are refused as before.
func TestRequestsWithoutASessionAreStillJustRefused(t *testing.T) {
	e := newEnv(t)
	e.srv.SetWriteLimit(1, 1, nil)
	for i := 0; i < 3; i++ {
		if r := e.raw("", "POST", "/api/sync/push", map[string]any{}); r.code != 401 {
			t.Fatalf("%d", r.code)
		}
	}
}
