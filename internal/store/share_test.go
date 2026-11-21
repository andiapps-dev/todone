package store

import (
	"strings"
	"testing"

	"todone-web-api/internal/merge"
)

func TestShareSettingsStartUnsetAndKeepWhatWasChosen(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "sam")
	d := newDev(t, "d1")
	list := newID()
	mustOK(t, push(t, s, u, d.list(list, "Reading")))

	got, err := s.ShareSettings(ctx, u.ID)
	if err != nil || got != (ShareSettings{}) {
		t.Fatalf("a new person: %+v %v", got, err)
	}
	if err := s.SaveShareSettings(ctx, u.ID, ShareSettings{ListID: list}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ShareSettings(ctx, u.ID); got != (ShareSettings{ListID: list, Ask: false}) {
		t.Fatalf("saved straight to the list: %+v", got)
	}
	// "Ask each time" keeps the list remembered, so switching back later does not lose it.
	if err := s.SaveShareSettings(ctx, u.ID, ShareSettings{ListID: list, Ask: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ShareSettings(ctx, u.ID); got != (ShareSettings{ListID: list, Ask: true}) {
		t.Fatalf("ask each time: %+v", got)
	}
	// Clearing the list is allowed.
	if err := s.SaveShareSettings(ctx, u.ID, ShareSettings{}); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ShareSettings(ctx, u.ID); got != (ShareSettings{}) {
		t.Fatalf("cleared: %+v", got)
	}
}

func TestOnlyAListThePersonCanAddToMayBeTheDefault(t *testing.T) {
	s := requireDB(t)
	owner, editor, viewer, stranger := mkUser(t, s, "olga"), mkUser(t, s, "ed"), mkUser(t, s, "vic"), mkUser(t, s, "sid")
	d := newDev(t, "d1")
	list := newID()
	mustOK(t, push(t, s, owner, d.list(list, "Shared")))
	if err := s.SetMember(ctx, owner.ID, list, editor.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, owner.ID, list, viewer.ID, "viewer"); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		who  User
		list string
		want string // "" = accepted
	}{
		"the owner":            {owner, list, ""},
		"an editor":            {editor, list, ""},
		"a viewer":             {viewer, list, "choose a list you can add to"},
		"someone with no part": {stranger, list, "choose a list you can add to"},
		"a list that is not":   {owner, newID(), "choose a list you can add to"},
		"not even an id":       {owner, "banana", "bad list id"},
	} {
		err := s.SaveShareSettings(ctx, c.who.ID, ShareSettings{ListID: c.list})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestADefaultListThatIsNoLongerAvailableReadsAsNone(t *testing.T) {
	s := requireDB(t)
	owner, editor := mkUser(t, s, "olga"), mkUser(t, s, "ed")
	d := newDev(t, "d1")
	list := newID()
	mustOK(t, push(t, s, owner, d.list(list, "Shared")))
	if err := s.SetMember(ctx, owner.ID, list, editor.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveShareSettings(ctx, editor.ID, ShareSettings{ListID: list, Ask: true}); err != nil {
		t.Fatal(err)
	}

	// Demoted to a viewer: they can no longer add to it.
	if err := s.SetMember(ctx, owner.ID, list, editor.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ShareSettings(ctx, editor.ID); got.ListID != "" || !got.Ask {
		t.Fatalf("as a viewer: %+v (the list should read as none, the preference to ask kept)", got)
	}
	// Restored, then removed altogether.
	if err := s.SetMember(ctx, owner.ID, list, editor.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ShareSettings(ctx, editor.ID); got.ListID != list {
		t.Fatalf("as an editor again: %+v", got)
	}
	if err := s.RemoveMember(ctx, owner.ID, list, editor.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ShareSettings(ctx, editor.ID); got.ListID != "" {
		t.Fatalf("removed from the list: %+v", got)
	}
	// The owner deletes the list.
	if err := s.SaveShareSettings(ctx, owner.ID, ShareSettings{ListID: list}); err != nil {
		t.Fatal(err)
	}
	mustOK(t, push(t, s, owner, d.change(merge.TypeList, list, "deleted", true)))
	if got, _ := s.ShareSettings(ctx, owner.ID); got.ListID != "" {
		t.Fatalf("a deleted list: %+v", got)
	}
}

func TestShareAndNotificationSettingsDoNotDisturbEachOther(t *testing.T) {
	s := requireDB(t)
	u := mkUser(t, s, "sam")
	d := newDev(t, "d1")
	list := newID()
	mustOK(t, push(t, s, u, d.list(list, "Reading")))

	if err := s.SaveSettings(ctx, u.ID, Settings{PushEnabled: false, SnoozeMinutes: 30, QuietStart: "22:00", QuietEnd: "07:00"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveShareSettings(ctx, u.ID, ShareSettings{ListID: list}); err != nil {
		t.Fatal(err)
	}
	n, _ := s.Settings(ctx, u.ID)
	if n.PushEnabled || n.SnoozeMinutes != 30 || n.QuietStart != "22:00" {
		t.Fatalf("choosing a share list changed the notification settings: %+v", n)
	}
	if err := s.SaveSettings(ctx, u.ID, Settings{PushEnabled: true, SnoozeMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ShareSettings(ctx, u.ID); got.ListID != list {
		t.Fatalf("saving notification settings lost the share list: %+v", got)
	}
	// And the share choice works for someone who has never saved any notification settings.
	other := mkUser(t, s, "kim")
	list2 := newID()
	mustOK(t, push(t, s, other, d.list(list2, "Kim's")))
	if err := s.SaveShareSettings(ctx, other.ID, ShareSettings{ListID: list2}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Settings(ctx, other.ID); n != DefaultSettings {
		t.Fatalf("a new settings row should keep the notification defaults: %+v", n)
	}
}
