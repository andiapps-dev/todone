package auth

import (
	"fmt"
	"strings"
	"sync"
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
		// Length is in characters, not bytes: the same words are as long in Greek or Chinese as in English.
		strings.Repeat("é", 200): "",
		strings.Repeat("é", 201): "at most 200",
		"密码密码密码密码密码":             "",            // ten characters, thirty bytes
		"密码密码":                   "at least 10", // four characters is short however many bytes it takes
		"😀😀😀😀😀😀😀😀😀😀":             "",
		"😀😀😀😀😀":                  "at least 10",
		strings.Repeat("😀", 200): "", // 800 bytes, the most 200 characters can be
		strings.Repeat("😀", 201): "at most 200",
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

func TestFitsToTry(t *testing.T) {
	for _, c := range []struct {
		pw string
		ok bool
	}{{"", true}, {strings.Repeat("a", 200), true}, {strings.Repeat("a", 201), false}, {strings.Repeat("é", 200), true},
		{strings.Repeat("é", 201), false}, {strings.Repeat("😀", 200), true}, {strings.Repeat("😀", 201), false},
		{strings.Repeat("x", 100000), false}} {
		if got := fitsToTry(c.pw); got != c.ok {
			t.Errorf("%d bytes: %v", len(c.pw), got)
		}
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

func TestThrottleTakeCountsAtOnceAndGiveReturnsATry(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	th := newThrottle(3, time.Minute)
	th.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if b, _ := th.take("k"); b {
			t.Fatalf("refused try %d", i+1)
		}
	}
	b, wait := th.take("k")
	if !b || wait <= 0 || wait > time.Minute {
		t.Fatalf("the 4th try was not refused: %v %v", b, wait)
	}
	if len(th.fails["k"]) != 3 {
		t.Fatalf("a refused try was counted: %d", len(th.fails["k"]))
	}
	th.give("k") // one of them was a good sign-in
	if b, _ := th.take("k"); b {
		t.Fatal("a try that was handed back is still counted")
	}
	th.give("nobody") // nothing to give back is fine
	th.clear("k")
	th.take("k")
	th.give("k")
	if len(th.fails) != 0 {
		t.Fatal("giving back the only try left the key behind")
	}
}

func TestThrottleTakeIsAtomicUnderParallelTries(t *testing.T) {
	th := newThrottle(8, time.Minute)
	var mu sync.Mutex
	allowed := 0
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b, _ := th.take("admin"); !b {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 8 {
		t.Fatalf("%d of 200 simultaneous tries were allowed; the limit is 8", allowed)
	}
}

func TestAFloodOfNewNamesDoesNotPushOutANameUnderAttack(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	th := newThrottle(8, time.Minute)
	th.max = 5
	th.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		th.fail("admin")
		now = now.Add(time.Second)
	}
	for i := 0; i < 50; i++ { // the attacker makes up names, one try each
		th.fail("made-up-" + string(rune('a'+i%26)) + string(rune('a'+i/26)))
		now = now.Add(time.Second)
	}
	if got := len(th.fails["admin"]); got != 5 {
		t.Fatalf("the name under attack kept %d of its 5 failures", got)
	}
	if len(th.fails) > 5 {
		t.Fatalf("the table grew past its bound: %d", len(th.fails))
	}
}

func TestOnlyAFewPasswordsAreHashedAtOnce(t *testing.T) {
	hash, err := HashPassword("a password to check")
	if err != nil {
		t.Fatal(err)
	}
	var held []func()
	for i := 0; i < cap(hashSlots); i++ {
		held = append(held, hashSlot())
	}
	done := make(chan bool)
	go func() { done <- VerifyPassword("a password to check", hash) }()
	select {
	case <-done:
		t.Fatal("a password was hashed while every slot was taken")
	case <-time.After(200 * time.Millisecond):
	}
	held[0]() // a slot frees up: the waiting check goes ahead and gets the right answer
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("the waiting check answered wrongly")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting check never ran")
	}
	for _, r := range held[1:] {
		r()
	}
}

func TestKnownAddressesExpireAndAreBounded(t *testing.T) {
	l := &local{known: map[string]time.Time{}}
	if l.isKnown("ada|1.1.1.1") {
		t.Fatal("an address nobody signed in from is known")
	}
	l.remember("ada|1.1.1.1")
	if !l.isKnown("ada|1.1.1.1") {
		t.Fatal("a place that just signed in is not remembered")
	}
	l.known["ada|1.1.1.1"] = time.Now().Add(-time.Minute) // 30 days have passed
	if l.isKnown("ada|1.1.1.1") {
		t.Fatal("a remembered place never expires")
	}
	if len(l.known) != 0 {
		t.Fatal("an expired place was left in the table")
	}
	for i := 0; i < knownMax; i++ {
		l.known["p"+strconvItoa(i)] = time.Now().Add(time.Hour)
	}
	l.remember("new|2.2.2.2")
	if len(l.known) > knownMax || !l.isKnown("new|2.2.2.2") {
		t.Fatalf("the table is not bounded or lost the newest place: %d", len(l.known))
	}
}

func strconvItoa(i int) string { return fmt.Sprint(i) }

// Found by mutation testing (mutate-auth.sh): the eviction rules of the bounded table had no test of their own.
func TestThrottleEvictionOnlyWhenReallyNeeded(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	th := newThrottle(5, time.Minute)
	th.max = 3
	th.now = func() time.Time { return now }

	// Someone already in the table failing again makes no room needed: nobody else is pushed out.
	for _, k := range []string{"a", "b", "c"} {
		th.fail(k)
		now = now.Add(time.Second)
	}
	th.fail("c")
	for _, k := range []string{"a", "b", "c"} {
		if _, ok := th.fails[k]; !ok {
			t.Fatalf("%q was pushed out by a key already in the table", k)
		}
	}

	// Full, but one entry has aged out: sweeping it makes room, so no live key is evicted.
	th = newThrottle(5, time.Minute)
	th.max = 3
	th.now = func() time.Time { return now }
	th.fail("old")
	now = now.Add(2 * time.Minute)
	th.fail("b")
	th.fail("c")
	th.fail("d")
	for _, k := range []string{"b", "c", "d"} {
		if _, ok := th.fails[k]; !ok {
			t.Fatalf("live key %q was evicted although an aged-out one could be swept instead", k)
		}
	}

	// Full of live keys: the one with the fewest failures goes, even if it is the newest, so a name under attack stays.
	th = newThrottle(5, time.Minute)
	th.max = 3
	th.now = func() time.Time { return now }
	th.fail("attacked")
	th.fail("attacked")
	now = now.Add(time.Second)
	th.fail("x")
	now = now.Add(time.Second)
	th.fail("y")
	now = now.Add(time.Second)
	th.fail("z")
	if _, ok := th.fails["attacked"]; !ok {
		t.Fatal("the name under attack was pushed out by one-off names")
	}
	if _, ok := th.fails["x"]; ok {
		t.Fatal("the oldest one-off name was kept")
	}
}

func TestThrottleHoldsExactlyTenThousandKeys(t *testing.T) {
	th := newThrottle(3, time.Minute)
	for i := 0; i < 10001; i++ {
		th.fail(fmt.Sprintf("name-%d", i))
	}
	if len(th.fails) != 10000 {
		t.Fatalf("table holds %d keys, want exactly 10000", len(th.fails))
	}
}

func TestThrottleSaysNoWaitWhenNotBlocked(t *testing.T) {
	th := newThrottle(3, time.Minute)
	if b, wait := th.blocked("nobody"); b || wait != 0 {
		t.Fatalf("blocked: %v %v", b, wait)
	}
	if b, wait := th.take("nobody"); b || wait != 0 {
		t.Fatalf("take: %v %v", b, wait)
	}
}
