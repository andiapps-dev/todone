package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLocalAccounts(t *testing.T) {
	s := requireDB(t)
	u, err := s.CreateLocalUser(ctx, "  Ada ", "Ada L", true)
	if err != nil || u.Username != "ada" || !u.IsAdmin {
		t.Fatalf("create: %+v %v", u, err)
	}
	if _, err := s.CreateLocalUser(ctx, "ADA", "x", false); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.CreateLocalUser(ctx, " ", "x", false); err == nil {
		t.Fatal("blank username accepted")
	}
	// A new person has an Inbox and no password yet.
	if lu, err := s.LocalUserByName(ctx, "Ada"); err != nil || lu.PasswordHash != "" || lu.ID != u.ID {
		t.Fatalf("by name: %+v %v", lu, err)
	}
	if _, err := s.LocalUserByID(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LocalUserByID(ctx, newID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	// Someone who signs in through OIDC is not a local account.
	mkUser(t, s, "oidcperson")
	if _, err := s.LocalUserByName(ctx, "oidcperson"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("oidc person found as local: %v", err)
	}
	// An admin with no password cannot sign in, so does not count yet.
	if ok, err := s.HasLocalAdmin(ctx); err != nil || ok {
		t.Fatalf("has admin before a password: %v %v", ok, err)
	}
	if err := s.MarkSignedIn(ctx, u.ID); err != nil {
		t.Fatal(err)
	}

	// SetPassword ends sessions and open links.
	tok, _ := s.CreateSession(ctx, u.ID, "ua", time.Hour)
	link, err := s.CreateLink(ctx, u.ID, LinkInvite, "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(ctx, u.ID, "hash1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, tok, time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session survived password change: %v", err)
	}
	if _, _, err := s.LinkUser(ctx, link); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link survived password change: %v", err)
	}
	if lu, _ := s.LocalUserByName(ctx, "ada"); lu.PasswordHash != "hash1" {
		t.Fatal("hash not stored")
	}
	if ok, err := s.HasLocalAdmin(ctx); err != nil || !ok {
		t.Fatalf("has admin: %v %v", ok, err)
	}
	if err := s.SetLocalAdmin(ctx, u.ID, false); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote the last admin: %v", err)
	}
	if err := s.SetPassword(ctx, mkUser(t, s, "notlocal").ID, "h"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set password on a non-local account: %v", err)
	}
}

func TestAccountLinks(t *testing.T) {
	s := requireDB(t)
	admin, _ := s.CreateLocalUser(ctx, "boss", "Boss", true)
	u, _ := s.CreateLocalUser(ctx, "newbie", "New", false)

	if _, err := s.CreateLink(ctx, mkUser(t, s, "oidc2").ID, LinkInvite, "", time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link for a non-local account: %v", err)
	}
	first, err := s.CreateLink(ctx, u.ID, LinkInvite, admin.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// A newer link cancels the older one.
	second, err := s.CreateLink(ctx, u.ID, LinkReset, admin.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LinkUser(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old link still works: %v", err)
	}
	who, kind, err := s.LinkUser(ctx, second)
	if err != nil || who.ID != u.ID || kind != LinkReset {
		t.Fatalf("peek: %+v %q %v", who, kind, err)
	}
	if _, _, err := s.LinkUser(ctx, "nonsense"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown link accepted")
	}

	tok, _ := s.CreateSession(ctx, u.ID, "ua", time.Hour)
	got, err := s.UseLink(ctx, second, "newhash")
	if err != nil || got.ID != u.ID {
		t.Fatalf("use: %+v %v", got, err)
	}
	if _, err := s.UseLink(ctx, second, "again"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link used twice: %v", err)
	}
	if _, err := s.SessionUser(ctx, tok, time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatal("old session survived a reset")
	}
	if lu, _ := s.LocalUserByName(ctx, "newbie"); lu.PasswordHash != "newhash" {
		t.Fatal("password not set by link")
	}

	// Expired and blocked-account links are refused.
	l3, _ := s.CreateLink(ctx, u.ID, LinkReset, "", -time.Minute) // already past its time
	if _, _, err := s.LinkUser(ctx, l3); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired link accepted")
	}
	if _, err := s.UseLink(ctx, l3, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired link used")
	}
	l4, _ := s.CreateLink(ctx, u.ID, LinkReset, "", time.Hour)
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET disabled=true WHERE id=$1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LinkUser(ctx, l4); !errors.Is(err, ErrNotFound) {
		t.Fatal("link for a blocked person accepted")
	}
	if _, err := s.UseLink(ctx, l4, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal("link for a blocked person used")
	}
}

func TestFaultsInLocalAccounts(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "local accounts", func() func(*Store) error {
		name := "fl" + strings.ReplaceAll(newID(), "-", "")[:12]
		return func(s *Store) error {
			a, err := s.CreateLocalUser(ctx, name+"a", "A", true)
			if err != nil {
				return err
			}
			b, err := s.CreateLocalUser(ctx, name+"b", "B", true)
			if err != nil {
				return err
			}
			if _, err := s.LocalUserByName(ctx, name+"a"); err != nil {
				return err
			}
			if _, err := s.LocalUserByID(ctx, a.ID); err != nil {
				return err
			}
			if err := s.MarkSignedIn(ctx, a.ID); err != nil {
				return err
			}
			l1, err := s.CreateLink(ctx, a.ID, LinkInvite, "", time.Hour)
			if err != nil {
				return err
			}
			if _, _, err := s.LinkUser(ctx, l1); err != nil {
				return err
			}
			if _, err := s.UseLink(ctx, l1, "h"); err != nil {
				return err
			}
			if err := s.SetPassword(ctx, b.ID, "h"); err != nil {
				return err
			}
			if _, err := s.HasLocalAdmin(ctx); err != nil {
				return err
			}
			if err := s.SetLocalAdmin(ctx, b.ID, false); err != nil {
				return err
			}
			return s.SetLocalAdmin(ctx, b.ID, true)
		}
	}, false)
}

func TestServerSecretIsMadeOnceAndKept(t *testing.T) {
	s := requireDB(t)
	name := "t-" + newID()
	made := 0
	mk := func() (string, error) { made++; return "v" + newID(), nil }
	a, err := s.ServerSecret(ctx, name, mk)
	if err != nil || a == "" {
		t.Fatal(a, err)
	}
	b, err := s.ServerSecret(ctx, name, mk)
	if err != nil || b != a || made != 1 {
		t.Fatalf("second read: %q vs %q, made %d times", b, a, made)
	}
	if _, err := s.ServerSecret(ctx, "x-"+newID(), func() (string, error) { return "", errors.New("no") }); err == nil {
		t.Fatal("a failure to make the secret was swallowed")
	}
}

func TestFaultsInServerSecret(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "server secret", func() func(*Store) error {
		name := "f-" + newID()
		return func(s *Store) error {
			_, err := s.ServerSecret(ctx, name, func() (string, error) { return "x", nil })
			return err
		}
	}, true)
}

func TestAPasswordChangeEndsKeysAndConnectionCodesAndSaysSo(t *testing.T) {
	s := requireDB(t)
	for _, via := range []string{"SetPassword", "UseLink"} {
		u, err := s.CreateLocalUser(ctx, "end-"+strings.ToLower(via), "x", false)
		if err != nil {
			t.Fatal(err)
		}
		other, err := s.CreateLocalUser(ctx, "keep-"+strings.ToLower(via), "x", false)
		if err != nil {
			t.Fatal(err)
		}
		mine, _, err := s.CreateToken(ctx, u.ID, "one", []string{"read"})
		if err != nil {
			t.Fatal(err)
		}
		theirs, _, err := s.CreateToken(ctx, other.ID, "theirs", []string{"read"})
		if err != nil {
			t.Fatal(err)
		}
		switch via {
		case "SetPassword":
			err = s.SetPassword(ctx, u.ID, "hash")
		default:
			var secret string
			if secret, err = s.CreateLink(ctx, u.ID, LinkReset, "", time.Hour); err == nil {
				_, err = s.UseLink(ctx, secret, "hash")
			}
		}
		if err != nil {
			t.Fatal(via, err)
		}
		if _, _, err := s.KeyUser(ctx, mine); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: the key still works after the password changed: %v", via, err)
		}
		if _, _, err := s.KeyUser(ctx, theirs); err != nil {
			t.Fatalf("%s: someone else's key was ended: %v", via, err)
		}
		evs, err := s.KeyEvents(ctx, u.ID, 10)
		if err != nil || len(evs) == 0 || evs[0].Event != "password_changed" || evs[0].KeyLabel != "one" {
			t.Fatalf("%s: key history %+v %v", via, evs, err)
		}
	}
}

func TestSearchPeopleExactOnlyFindsTheNamedPerson(t *testing.T) {
	s := requireDB(t)
	me, _ := s.CreateLocalUser(ctx, "finder", "Finder", false)
	for _, n := range []string{"ann", "annabel"} {
		if _, err := s.CreateLocalUser(ctx, n, "Display "+n, false); err != nil {
			t.Fatal(err)
		}
	}
	names := func(q string, exact bool) string {
		ps, err := s.SearchPeople(ctx, me.ID, q, exact)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range ps {
			out = append(out, p.Username)
		}
		return strings.Join(out, ",")
	}
	if got := names("an", false); got != "ann,annabel" {
		t.Fatalf("normal search: %q", got)
	}
	for _, q := range []string{"an", "nabel", "display", "%"} {
		if got := names(q, true); got != "" {
			t.Fatalf("exact search %q found %q", q, got)
		}
	}
	if got := names("ANN", true); got != "ann" {
		t.Fatalf("exact search by username: %q", got)
	}
	if got := names("finder", true); got != "" {
		t.Fatalf("found the caller: %q", got)
	}
}
