package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil || !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash: %q %v", h, err)
	}
	if !VerifyPassword("correct horse battery", h) || VerifyPassword("correct horse batterz", h) || VerifyPassword("", h) {
		t.Fatal("verify gave the wrong answer")
	}
	h2, _ := HashPassword("correct horse battery")
	if h == h2 {
		t.Fatal("two hashes of one password are the same: the salt is not random")
	}
}

func TestVerifyRefusesHashesItCannotRead(t *testing.T) {
	good, _ := HashPassword("x")
	parts := strings.Split(good, "$")
	with := func(i int, v string) string {
		p := append([]string(nil), parts...)
		p[i] = v
		return strings.Join(p, "$")
	}
	for name, h := range map[string]string{
		"empty":         "",
		"wrong type":    with(1, "argon2i"),
		"short":         "$argon2id$v=19",
		"bad version":   with(2, "v=18"),
		"unparsable v":  with(2, "v=x"),
		"unparsable m":  with(3, "m=x,t=2,p=1"),
		"zero memory":   with(3, "m=0,t=2,p=1"),
		"huge memory":   with(3, "m=99999999,t=2,p=1"),
		"zero time":     with(3, "m=1024,t=0,p=1"),
		"huge time":     with(3, "m=1024,t=99,p=1"),
		"zero threads":  with(3, "m=1024,t=2,p=0"),
		"bad salt":      with(4, "!!!"),
		"empty salt":    with(4, ""),
		"bad key":       with(5, "!!!"),
		"empty key":     with(5, ""),
		"plain text":    "hunter2",
		"a bare sha256": strings.Repeat("a", 64),
	} {
		if VerifyPassword("x", h) {
			t.Fatalf("%s: accepted", name)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, want := range map[string]string{
		"short":                  "at least 10",
		strings.Repeat("a", 201): "at most 200",
		"  Ada  ":                "at least 10", // too short first
		"ADAADAADAADA":           "",
		"just some long words":   "",
		strings.Repeat("é", 100): "", // bytes, not characters: 200 bytes is the limit
		strings.Repeat("é", 101): "at most 200",
	} {
		err := CheckPassword(pw, "ada")
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Fatalf("%q: %v (want %q)", pw[:min(len(pw), 6)], err, want)
		}
	}
	if err := CheckPassword("longusername1", "longusername1"); err == nil || !strings.Contains(err.Error(), "username") {
		t.Fatalf("password equal to the username: %v", err)
	}
	if err := CheckPassword(" LongUserName1 ", "longusername1"); err == nil {
		t.Fatal("password equal to the username, differently cased and spaced")
	}
}

func TestValidUsername(t *testing.T) {
	for s, ok := range map[string]bool{"ada": true, " Ada ": true, "a.b-c_d": true, "x1": true, "a": false, "": false, "-ab": false, ".ab": false,
		"has space": false, "ünï": false, strings.Repeat("a", 32): true, strings.Repeat("a", 33): false} {
		if ValidUsername(s) != ok {
			t.Fatalf("%q: want %v", s, ok)
		}
	}
}

func TestThrottle(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	th := newThrottle(3, time.Minute)
	th.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if b, _ := th.blocked("k"); b {
			t.Fatalf("blocked after %d", i)
		}
		th.fail("k")
		now = now.Add(5 * time.Second)
	}
	b, wait := th.blocked("k")
	if !b || wait <= 0 || wait > time.Minute {
		t.Fatalf("not blocked after 3: %v %v", b, wait)
	}
	if b, _ := th.blocked("other"); b {
		t.Fatal("another key is blocked")
	}
	now = now.Add(time.Minute) // the failures age out
	if b, _ := th.blocked("k"); b {
		t.Fatal("still blocked after the window")
	}
	th.fail("k")
	th.clear("k")
	if len(th.fails) != 0 {
		t.Fatal("clear left something behind")
	}
}

func TestThrottleTableIsBounded(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	th := newThrottle(3, time.Minute)
	th.max = 3
	th.now = func() time.Time { return now }
	for _, k := range []string{"a", "b", "c"} {
		th.fail(k)
		now = now.Add(time.Second)
	}
	th.fail("d") // full of live keys: the oldest makes way
	if len(th.fails) != 3 {
		t.Fatalf("size %d", len(th.fails))
	}
	if _, ok := th.fails["a"]; ok {
		t.Fatal("the oldest key was kept")
	}
	now = now.Add(time.Hour) // all aged out: a new key needs no eviction
	th.fail("e")
	if len(th.fails) != 1 {
		t.Fatalf("aged-out keys not swept: %d", len(th.fails))
	}
}

func TestLocalNeedsAStoreWithAccounts(t *testing.T) {
	if _, err := New(Config{BaseURL: "http://x", Local: true}, nil); err == nil {
		t.Fatal("local sign-in accepted a store with no local accounts")
	}
}
