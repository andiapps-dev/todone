package api

import (
	"context"
	"strings"
	"testing"
)

type peopleResp struct {
	People []struct {
		UserID, Username, DisplayName string
	}
}

func (p *person) people(q string) []string {
	p.e.t.Helper()
	r := p.do("GET", "/api/people?q="+q, nil)
	if r.code != 200 {
		p.e.t.Fatalf("people %q: %d %s", q, r.code, r.body)
	}
	var out peopleResp
	r.json(p.e.t, &out)
	names := []string{}
	for _, x := range out.People {
		names = append(names, x.Username)
	}
	return names
}

func same(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

func TestPeoplePickerFindsWhoToShareWith(t *testing.T) {
	e := newEnv(t)
	sam, kim, kimberly, lee, blocked := e.signIn("sam"), e.signIn("kim"), e.signIn("kimberly"), e.signIn("lee"), e.signIn("kimblocked")
	if err := testStore.RevokeUser(context.Background(), blocked.user.ID); err != nil {
		t.Fatal(err)
	}
	if r := e.raw("", "GET", "/api/people?q=ki", nil); r.code != 401 {
		t.Fatalf("without a session: %d", r.code)
	}

	if got := sam.people("ki"); !same(got, []string{"kim", "kimberly"}) {
		t.Fatalf("by username start: %v (the blocked person and Sam himself must not appear)", got)
	}
	if got := sam.people("@KIM"); !same(got, []string{"kim", "kimberly"}) {
		t.Fatalf("an @ and capitals are ignored: %v", got)
	}
	if got := sam.people("erly"); !same(got, []string{"kimberly"}) { // inside the display name ("Kimberly")
		t.Fatalf("by part of the display name: %v", got)
	}
	if got := sam.people("sam"); len(got) != 0 {
		t.Fatalf("the caller was offered themselves: %v", got)
	}
	for _, wild := range []string{"%25", "_", "%25%25"} { // LIKE wildcards are plain characters
		if got := sam.people(wild); len(got) != 0 {
			t.Fatalf("wildcard %q matched people: %v", wild, got)
		}
	}
	if r := sam.do("GET", "/api/people?q="+strings.Repeat("a", 51), nil); r.code != 400 {
		t.Fatalf("an over-long search: %d", r.code)
	}

	// With no text: the people already shared with, so the usual choices are one tap away.
	if got := sam.people(""); len(got) != 0 {
		t.Fatalf("before sharing anything: %v", got)
	}
	list := sam.newList("Groceries")
	if r := sam.share(list, kim, "editor"); r.code >= 300 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	if got := sam.people(""); !same(got, []string{"kim"}) {
		t.Fatalf("the owner's suggestions: %v", got)
	}
	if got := kim.people(""); !same(got, []string{"sam"}) {
		t.Fatalf("the member's suggestions: %v", got)
	}
	if r := sam.share(list, lee, "viewer"); r.code >= 300 {
		t.Fatalf("share: %d", r.code)
	}
	if got := kim.people(""); !same(got, []string{"lee", "sam"}) { // a co-member counts too
		t.Fatalf("co-members: %v", got)
	}
	_ = kimberly
}
