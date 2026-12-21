package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"todone-web-api/internal/auth"
)

// Fixes from the review of local accounts: what a stranger can see, how fast passwords can be guessed, who can be
// locked out, and what a new password ends.

// localPerson is a signed-in, non-admin local account.
func (e *env) localPerson(name string) *person {
	e.t.Helper()
	u := addLocal(e.t, name, goodPass, false)
	tok, err := testStore.CreateSession(context.Background(), u.ID, "test", time.Hour)
	if err != nil {
		e.t.Fatal(err)
	}
	return &person{e: e, user: u, token: tok}
}

func TestOpenSignupDoesNotLetAStrangerBrowseTheAccounts(t *testing.T) {
	e := localEnv(t, func(c *auth.Config) { c.AllowSignup = true })
	stranger := e.localPerson("stranger")
	addLocal(t, "admin", goodPass, true)
	addLocal(t, "kim", goodPass, false)
	addLocal(t, "kimberly", goodPass, false)

	// Searching by the start of a name, or part of a display name, finds nobody.
	for _, q := range []string{"a", "ki", "adm", "imber"} {
		if got := stranger.people(q); len(got) != 0 {
			t.Fatalf("search %q listed accounts on a server with open signup: %v", q, got)
		}
	}
	// Typing a person's whole username still works, which is how a list is shared with someone you know.
	if got := stranger.people("KIM"); !same(got, []string{"kim"}) {
		t.Fatalf("an exact username: %v", got)
	}
	if got := stranger.people("stranger"); len(got) != 0 {
		t.Fatalf("the caller found themselves: %v", got)
	}

	// With signup off, the same server offers the normal search.
	closed := localEnv(t)
	sam := closed.localPerson("sam")
	addLocal(t, "kimmy", goodPass, false)
	if got := sam.people("ki"); !same(got, []string{"kimmy"}) {
		t.Fatalf("with signup off: %v", got)
	}
}

// postLogin sends a sign-in as a client that has its own form token and the given forwarded address.
func (e *env) postLogin(user, pass, addr string) (int, string) {
	b := e.formClient()
	tok := b.formToken("/auth/login")
	code, body, _ := b.do("POST", "/auth/login", url.Values{"csrf": {tok}, "username": {user}, "password": {pass}}, "X-Forwarded-For", addr)
	return code, body
}

func TestParallelGuessesAreCountedBeforeTheyAreChecked(t *testing.T) {
	e := localEnv(t)
	addLocal(t, "admin", goodPass, true)
	const n = 30
	clients := make([]*formClient, n)
	tokens := make([]string, n)
	for i := range clients {
		clients[i] = e.formClient()
		tokens[i] = clients[i].formToken("/auth/login")
	}
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range clients {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i], _, _ = clients[i].do("POST", "/auth/login", url.Values{"csrf": {tokens[i]}, "username": {"admin"}, "password": {"guess " + strings.Repeat("x", i+1)}})
		}(i)
	}
	close(start)
	wg.Wait()
	checked, refused := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusUnauthorized:
			checked++
		case http.StatusTooManyRequests:
			refused++
		default:
			t.Fatalf("unexpected answer %d", c)
		}
	}
	// 8 tries are allowed for a name from one address; before the fix every one of the 30 was checked.
	if checked > 8 || refused < n-8 {
		t.Fatalf("%d guesses were checked and %d refused; at most 8 may be checked", checked, refused)
	}
}

func TestStrangersCannotLockAPersonOutFromTheirOwnPlace(t *testing.T) {
	e := localEnv(t, func(c *auth.Config) { c.TrustProxy = true })
	addLocal(t, "admin", goodPass, true)

	// The owner signs in from home, so that address is known.
	if code, _ := e.postLogin("admin", goodPass, "198.51.100.1"); code != 303 {
		t.Fatalf("the owner at home: %d", code)
	}
	// One stranger spends the 8 tries a name gets from one address.
	for i := 0; i < 8; i++ {
		if code, _ := e.postLogin("admin", "wrong guess "+strings.Repeat("a", i+1), "203.0.113.9"); code != 401 {
			t.Fatalf("stranger try %d: %d", i, code)
		}
	}
	if code, _ := e.postLogin("admin", goodPass, "203.0.113.9"); code != 429 {
		t.Fatalf("the stranger's own address is held: %d", code)
	}
	// ...but that does not lock the owner out, from home or from a new place.
	if code, _ := e.postLogin("admin", goodPass, "198.51.100.1"); code != 303 {
		t.Fatalf("the owner at home after the stranger's tries: %d", code)
	}
	if code, _ := e.postLogin("admin", goodPass, "192.0.2.77"); code != 303 {
		t.Fatalf("the owner from a new address after one stranger's tries: %d", code)
	}

	// Many strangers together can use up the ceiling on the name: a new place is then refused for a while, but the
	// owner's usual place still works.
	for i := 0; i < 40; i++ {
		e.postLogin("admin", "spread guess "+strings.Repeat("b", i+1), "10.1.0."+string(rune('a'+i%26))+strings.Repeat("z", i/26))
	}
	if code, _ := e.postLogin("admin", goodPass, "192.0.2.200"); code != 429 {
		t.Fatalf("a never-seen address while the name is under heavy guessing: %d", code)
	}
	if code, _ := e.postLogin("admin", goodPass, "198.51.100.1"); code != 303 {
		t.Fatalf("the owner's usual place while the name is under heavy guessing: %d", code)
	}
}

func TestANewPasswordEndsKeysAndConnectionCodes(t *testing.T) {
	e := localEnv(t)
	kim := e.localPerson("kim")
	key := kim.mintKey("backup", "read")
	use := func(tok string) int {
		return e.raw("", "GET", "/api/v1/lists", nil, "Authorization", "Bearer "+tok).code
	}
	if c := use(key.Token); c != 200 {
		t.Fatalf("the key before the change: %d", c)
	}

	// Changing the password in Settings ends it.
	r := kim.do("POST", "/api/me/password", map[string]string{"current": goodPass, "new": "a brand new password"})
	if r.code != 204 {
		t.Fatalf("change password: %d %s", r.code, r.body)
	}
	if c := use(key.Token); c != 401 {
		t.Fatalf("the key after a password change: %d", c)
	}
	evs, err := testStore.KeyEvents(context.Background(), kim.user.ID, 20)
	if err != nil || !strings.Contains(kinds(evs), "password_changed") {
		t.Fatalf("the key history does not say why it ended: %v %v", kinds(evs), err)
	}

	// An admin's reset link ends them too.
	admin := e.adminPerson("boss")
	lee := e.localPerson("lee")
	leeKey := lee.mintKey("script", "read")
	var got struct{ Link string }
	admin.do("POST", "/api/admin/users/"+lee.user.ID+"/link", nil).json(t, &got)
	b := e.formClient()
	path := strings.TrimPrefix(got.Link, e.base)
	tok := b.formToken(path)
	pw := "another new password"
	if code, _, _ := b.do("POST", "/auth/link", url.Values{"csrf": {tok}, "token": {strings.TrimPrefix(path, "/auth/link/")}, "password": {pw}, "confirm": {pw}}); code != 303 {
		t.Fatalf("reset: %d", code)
	}
	if c := use(leeKey.Token); c != 401 {
		t.Fatalf("the key after a reset: %d", c)
	}
}

func TestChangingAPasswordIsHeldByTheCeilingOnTheName(t *testing.T) {
	e := localEnv(t, func(c *auth.Config) { c.TrustProxy = true })
	kim := e.localPerson("kim")
	for i := 0; i < 40; i++ { // strangers guessing at kim from many places use up the ceiling
		e.postLogin("kim", "spread guess "+strings.Repeat("c", i+1), "10.2.0."+string(rune('a'+i%26))+strings.Repeat("z", i/26))
	}
	r := kim.do("POST", "/api/me/password", map[string]string{"current": goodPass, "new": "a brand new password"})
	if r.code != http.StatusTooManyRequests {
		t.Fatalf("changing the password while the name is under heavy guessing: %d %s", r.code, r.body)
	}
}
