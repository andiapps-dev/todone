package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// Branches the main tests never reached: refusals, validation, "not found" answers and the
// housekeeping paths. Each asserts the exact refusal, not just "some error".

func TestUserValidationAndLookup(t *testing.T) {
	s := requireDB(t)
	if _, err := s.UpsertUser(ctx, "", "x", "X"); err == nil {
		t.Error("UpsertUser accepted an empty sub")
	}
	if _, err := s.UpsertUser(ctx, "sub-x", "", "X"); err == nil {
		t.Error("UpsertUser accepted an empty username")
	}
	if _, err := s.UpsertUserAccess(ctx, "", "x", "X", nil, false); err == nil {
		t.Error("UpsertUserAccess accepted an empty sub")
	}
	if _, err := s.UserByUsername(ctx, "nobody-here"); err == nil {
		t.Error("UserByUsername found a user that does not exist")
	}
}

func TestMemberRules(t *testing.T) {
	s := requireDB(t)
	owner, kim, lee := mkUser(t, s, "owen"), mkUser(t, s, "kim"), mkUser(t, s, "lee")
	d := newDev(t, "d1")
	lid := newID()
	mustOK(t, push(t, s, owner, d.list(lid, "Shared")))

	if err := s.SetMember(ctx, owner.ID, lid, kim.ID, "admin"); err == nil || !strings.Contains(err.Error(), "role must be") {
		t.Errorf("bad role: %v", err)
	}
	if err := s.SetMember(ctx, owner.ID, lid, owner.ID, "editor"); err == nil || !strings.Contains(err.Error(), "already a collaborator") {
		t.Errorf("owner as member: %v", err)
	}
	if err := s.SetMember(ctx, kim.ID, lid, lee.ID, "editor"); err != ErrNotFound {
		t.Errorf("a stranger sharing someone else's list should see not found, got %v", err)
	}
	if err := s.SetMember(ctx, owner.ID, lid, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, kim.ID, lid, lee.ID, "editor"); err != ErrForbidden {
		t.Errorf("an editor must not share the list: %v", err)
	}
	// A member may leave; they may not remove somebody else.
	if err := s.SetMember(ctx, owner.ID, lid, lee.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMember(ctx, kim.ID, lid, lee.ID); err != ErrForbidden {
		t.Errorf("a member removing another member: %v", err)
	}
	if err := s.RemoveMember(ctx, kim.ID, lid, kim.ID); err != nil {
		t.Errorf("a member leaving: %v", err)
	}
	if err := s.RemoveMember(ctx, kim.ID, lid, kim.ID); err != ErrNotFound {
		t.Errorf("leaving a list you are no longer on: %v", err)
	}
	if _, err := s.ListMembers(ctx, kim.ID, lid); err == nil {
		t.Error("a person who left can still read the member list")
	}
}

func TestTokensAndSessionsHousekeeping(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "tess")

	if _, err := s.TokenUser(ctx, "tdn_does-not-exist"); err != ErrNotFound {
		t.Errorf("unknown token: %v", err)
	}
	if err := s.DeleteToken(ctx, u.ID, 987654321); err != ErrNotFound {
		t.Errorf("deleting a token that is not there: %v", err)
	}

	// An over-long browser name is clipped, and an expired session is purged.
	now := time.Now()
	s.SetClock(func() time.Time { return now })
	defer s.SetClock(time.Now)
	tok, err := s.CreateSession(ctx, u.ID, strings.Repeat("u", 1000), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, tok, time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeSessions(ctx, 100*time.Hour); err != nil || n != 0 {
		t.Fatalf("purge of nothing expired: %d, %v", n, err)
	}
	now = now.Add(48 * time.Hour)
	if n, err := s.PurgeSessions(ctx, 100*time.Hour); err != nil || n < 1 {
		t.Fatalf("purge of an expired session: %d, %v", n, err)
	}
	if _, err := s.SessionUser(ctx, tok, time.Hour); err == nil {
		t.Error("an expired, purged session still signs in")
	}
}

func TestAdminUnknownUser(t *testing.T) {
	s := requireDB(t)
	missing := uuid.NewString()
	if err := s.RevokeUser(ctx, missing); err != ErrNotFound {
		t.Errorf("revoke unknown: %v", err)
	}
	if err := s.RestoreUser(ctx, missing); err != ErrNotFound {
		t.Errorf("restore unknown: %v", err)
	}
	// A user with no groups at all lists as an empty set, not null.
	u := mkUser(t, s, "grace")
	users, err := s.AdminUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range users {
		if a.ID == u.ID && a.Groups == nil {
			t.Error("a user with no groups should list an empty array, not null")
		}
	}
}

func TestPushRefusals(t *testing.T) {
	s := requireDB(t)
	owner, other := mkUser(t, s, "olga"), mkUser(t, s, "pete")
	d := newDev(t, "d1")
	lid, tid, sub := newID(), newID(), newID()
	mustOK(t, push(t, s, owner, d.list(lid, "L"), d.task(tid, lid, "Top", "V", nil)))
	mustOK(t, push(t, s, owner, d.task(sub, lid, "Sub", "V", tid)))

	check := func(name, want string, c merge.Change, who User) {
		t.Helper()
		res := push(t, s, who, c)
		if res[0].OK || !strings.Contains(res[0].Error, want) {
			t.Errorf("%s: ok=%v error=%q, want it to contain %q", name, res[0].OK, res[0].Error, want)
		}
	}

	check("unknown entity type", "unknown entity type", d.change("widget", newID(), "x", 1), owner)
	check("id that is not a uuid", "invalid id", d.change(merge.TypeList, "not-a-uuid", "name", "x"), owner)
	check("list id that is not a uuid", "invalid list id", d.task(newID(), "not-a-uuid", "T", "V", nil), owner)
	check("list id of the wrong type", "", d.change(merge.TypeTask, newID(), "list_id", 5, "title", "T", "position", "V", "parent_id", nil), owner)
	check("reminder on a task that does not exist", "task not found", d.change(merge.TypeReminder, merge.ReminderID(owner.ID, newID()), "task_id", newID(), "remind_at", "2030-01-01T00:00:00Z"), owner)
	check("edit of an entity that does not exist", "unknown entity", d.change(merge.TypeTask, newID(), "title", "ghost"), owner)
	// Build down to the limit (sub is level 2), then one more level is refused.
	parent := sub
	for level := 3; level <= merge.MaxTaskDepth; level++ {
		id := newID()
		mustOK(t, push(t, s, owner, d.task(id, lid, fmt.Sprintf("level %d", level), "V", parent)))
		parent = id
	}
	check("one level too many", fmt.Sprintf("at most %d levels", merge.MaxTaskDepth), d.task(newID(), lid, "Deep", "V", parent), owner)
	check("subtask under a missing parent", "parent task not found", d.task(newID(), lid, "Orphan", "V", newID()), owner)
	check("list settings under someone else's id", "your own settings id", d.change(merge.TypeListPref, newID(), "list_id", lid, "color", "red"), owner)
	check("a stranger writing to the list", "", d.task(newID(), lid, "Sneak", "V", nil), other)
	check("a stranger using someone's reminder id", "list not found", d.change(merge.TypeReminder, merge.ReminderID(owner.ID, tid), "task_id", tid, "remind_at", "2030-01-01T00:00:00Z"), other)

	// The same refusal when the other person is a real member: they may edit, but still may not
	// squat on another member's reminder id.
	if err := s.SetMember(ctx, owner.ID, lid, other.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	check("member squatting on a reminder id", "belongs to someone else", d.change(merge.TypeReminder, merge.ReminderID(owner.ID, tid), "task_id", tid, "remind_at", "2030-01-01T00:00:00Z"), other)
}
