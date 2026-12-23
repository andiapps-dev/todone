package store

import (
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

// A reminder can be made for someone else on the list. These tests are about who may make one, who is sent it, who is
// told when it is due, and what happens to it when the task changes hands.

func past() string {
	return time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Format(time.RFC3339)
}

func (w *opWorld) assign(t *testing.T, who User) {
	t.Helper()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.task, "assignee", who.ID)))
}

func (w *opWorld) due(t *testing.T, id string) (DueReminder, bool) {
	t.Helper()
	due, err := w.s.DueReminders(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.ID == id {
			return d, true
		}
	}
	return DueReminder{}, false
}

func TestOnlyAPersonWhoCanWorkOnTheListIsRemindedForSomeoneElse(t *testing.T) {
	w := opSetup(t)
	for who, want := range map[User]string{
		w.editor: "", w.helper: "", w.owner: "", w.viewer: "cannot work", w.stranger: "cannot work",
	} {
		res := push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past(), "for_user", who.ID))
		got := refused(res)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("a reminder for %s: %q, want %q", who.Username, got, want)
		}
	}
	// someone with nobody chosen is an ordinary reminder, with null as good as absent
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past(), "for_user", nil)))
	// a viewer may remind themselves but not someone else
	mustOK(t, push(t, w.s, w.viewer, w.dViewer.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past())))
	if msg := refused(push(t, w.s, w.viewer, w.dViewer.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID))); !strings.Contains(msg, "read-only") {
		t.Errorf("a viewer reminding someone else: %q", msg)
	}
	// naming oneself means "whoever has the task": fine for someone who can work on the list, not for a viewer
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID)))
	if msg := refused(push(t, w.s, w.viewer, w.dViewer.change(merge.TypeReminder, newID(), "task_id", w.task, "remind_at", past(), "for_user", w.viewer.ID))); !strings.Contains(msg, "read-only") {
		t.Errorf("a viewer naming themself: %q", msg)
	}
	// the person it is for can be changed later, under the same rules
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past())))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "for_user", w.helper.ID)))
	if msg := refused(push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "for_user", w.viewer.ID))); msg == "" {
		t.Error("a reminder was changed to be for a viewer")
	}
}

func TestAReminderMadeForSomeoneSyncsToThemAndOnlyThem(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID)))
	for who, want := range map[User]bool{w.owner: true, w.editor: true, w.helper: false, w.viewer: false} {
		p, err := w.s.Pull(ctx, who.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		var found *EntityOut
		for i, e := range p.Entities {
			if e.ID == id {
				found = &p.Entities[i]
			}
		}
		if (found != nil) != want {
			t.Errorf("%s is sent the reminder: %v, want %v", who.Username, found != nil, want)
		}
		// who it is from can be read off it: the person who made it wrote the task it points at
		if found != nil && found.Fields["task_id"].By != w.owner.ID {
			t.Errorf("%s can tell it is from %q, want the person who set it", who.Username, found.Fields["task_id"].By)
		}
	}
}

func TestTheRecipientAnswersAReminderButCannotHandItOn(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID)))
	// answering it: tick off, move it, remove it
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeReminder, id, "acked_for", past())))
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeReminder, id, "remind_at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))))
	// not handing it to someone else, nor taking it for themselves, nor anyone else's touching it
	for _, c := range []struct {
		who User
		d   *dev
		kv  []any
	}{
		{w.editor, w.dEditor, []any{"for_user", w.helper.ID}},
		{w.editor, w.dEditor, []any{"for_user", nil}},
		{w.helper, w.dOp, []any{"acked_for", past()}},
		{w.viewer, w.dViewer, []any{"deleted", true}},
	} {
		if msg := refused(push(t, w.s, c.who, c.d.change(merge.TypeReminder, id, c.kv...))); !strings.Contains(msg, "someone else") {
			t.Errorf("%s changing %v: %q", c.who.Username, c.kv, msg)
		}
	}
	mustOK(t, push(t, w.s, w.editor, w.dEditor.change(merge.TypeReminder, id, "deleted", true)))
}

func TestAReminderForSomeoneIsDeliveredToThemWhileTheyAreAssigned(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID, "tz", "UTC")))

	// nobody has the task: it is the setter's, as if nothing had been chosen
	d, ok := w.due(t, id)
	if !ok || d.RecipientID != w.owner.ID || d.FromName != "" {
		t.Fatalf("unassigned: %+v %v", d, ok)
	}
	// given to the person it is for: theirs, and it says who it is from
	w.assign(t, w.editor)
	d, ok = w.due(t, id)
	if !ok || d.RecipientID != w.editor.ID || d.OwnerID != w.owner.ID || d.FromName != "Olga" {
		t.Fatalf("assigned to the person it is for: %+v %v", d, ok)
	}
	// given to someone else: the reminder goes with the task, to its new person
	w.assign(t, w.helper)
	d, ok = w.due(t, id)
	if !ok || d.RecipientID != w.helper.ID || d.OwnerID != w.owner.ID || d.FromName != "Olga" {
		t.Fatalf("assigned to someone else: %+v %v", d, ok)
	}
	// given to the person who set it: it reads as their own
	w.assign(t, w.owner)
	d, ok = w.due(t, id)
	if !ok || d.RecipientID != w.owner.ID || d.FromName != "" {
		t.Fatalf("assigned to the setter: %+v %v", d, ok)
	}
	// given to no one: still the setter's, and it is not lost
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.task, "assignee", nil)))
	if d, ok = w.due(t, id); !ok || d.RecipientID != w.owner.ID {
		t.Fatalf("assigned to no one: %+v %v", d, ok)
	}
	// and to someone again: it picks up the new person, not the one it was first made for
	w.assign(t, w.editor)
	if d, _ = w.due(t, id); d.RecipientID != w.editor.ID {
		t.Errorf("assigned again: %+v", d)
	}
	// an ordinary reminder is the owner's whoever has the task
	own := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, own, "task_id", w.task, "remind_at", past(), "tz", "UTC")))
	if d, ok = w.due(t, own); !ok || d.RecipientID != w.owner.ID {
		t.Errorf("an ordinary reminder: %+v %v", d, ok)
	}
}

func TestAReminderFollowsTheTaskToWhoeverHasItAndEveryoneIsToldAboutIt(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID)))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "deleted", true))) // removed while it was Ed's
	mine := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, mine, "task_id", w.task, "remind_at", past()))) // for nobody else
	has := func(who User, rid string) (bool, string) {
		p, err := w.s.Pull(ctx, who.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range p.Entities {
			if e.ID == rid {
				return true, mustString(e.Fields["for_user"].Value)
			}
		}
		return false, ""
	}
	w.assign(t, w.helper)
	if ok, to := has(w.helper, id); !ok || to != w.helper.ID {
		t.Errorf("the new assignee is sent it, with their name on it, even though it was removed: %v %q", ok, to)
	}
	if ok, _ := has(w.editor, id); ok {
		t.Error("the person who no longer has the task is still sent it")
	}
	if ok, to := has(w.owner, id); !ok || to != w.helper.ID {
		t.Errorf("the setter still has it, now for the new person: %v %q", ok, to)
	}
	if ok, to := has(w.owner, mine); !ok || to != "" {
		t.Errorf("a reminder for nobody else was changed: %v %q", ok, to)
	}
	if ok, _ := has(w.helper, mine); ok {
		t.Error("the setter's own reminder was sent to the new assignee")
	}
}

func TestAReminderForSomeoneUsesTheirSettingsAndStopsWhenTheyLeave(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID, "tz", "UTC")))
	w.assign(t, w.editor)
	// their notification preferences decide, not the setter's
	if err := w.s.SaveSettings(ctx, w.editor.ID, Settings{PushEnabled: false, SnoozeMinutes: 25, NagMinutes: 60, DigestTime: DefaultDigestTime}); err != nil {
		t.Fatal(err)
	}
	d, ok := w.due(t, id)
	if !ok || d.Prefs.PushEnabled || d.Prefs.SnoozeMinutes != 25 {
		t.Fatalf("their settings: %+v %v", d.Prefs, ok)
	}
	// somebody taken off the list is told nothing more
	if err := w.s.SetMember(ctx, w.owner.ID, w.list, w.editor.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if d, ok = w.due(t, id); !ok || !d.ReadOnly {
		t.Errorf("a person made a viewer is told, without the Done button: %+v %v", d, ok)
	}
	if err := w.s.RemoveMember(ctx, w.owner.ID, w.list, w.editor.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok = w.due(t, id); ok {
		t.Error("a person who left the list was still sent the reminder")
	}
}

func TestTheRecipientCanSnoozeAndRemoveWhatWasMadeForThem(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID)))
	if err := w.s.SnoozeReminder(ctx, w.editor.ID, id, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("the recipient snoozing: %v", err)
	}
	if err := w.s.SnoozeReminder(ctx, w.helper.ID, id, time.Now().Add(time.Hour)); err != ErrNotFound {
		t.Errorf("someone else snoozing it: %v", err)
	}
	if err := w.s.CompleteReminderTask(ctx, w.editor.ID, id); err != nil {
		t.Fatalf("the recipient finishing the task: %v", err)
	}
}

func TestTickingARepeatingTaskMovesTheRemindersMadeForThePersonTicking(t *testing.T) {
	w := opSetup(t)
	day := time.Now().UTC().Format("2006-01-02")
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.repeating, "due_date", day, "assignee", w.editor.ID)))
	set, mine := newID(), newID()
	at := time.Now().UTC().Add(time.Hour).Truncate(time.Second).Format(time.RFC3339)
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, set, "task_id", w.repeating, "remind_at", at, "for_user", w.editor.ID, "tz", "UTC")))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, mine, "task_id", w.repeating, "remind_at", at, "tz", "UTC")))
	if err := w.s.CompleteTask(ctx, w.editor.ID, w.list, w.repeating); err != nil {
		t.Fatalf("ticking: %v", err)
	}
	moved := func(id string) bool {
		p, err := w.s.Pull(ctx, w.owner.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range p.Entities {
			if e.ID == id {
				return mustString(e.Fields["remind_at"].Value) != at
			}
		}
		t.Fatalf("reminder %s not found", id)
		return false
	}
	if !moved(set) {
		t.Error("the reminder made for the person who ticked did not move on")
	}
	if moved(mine) {
		t.Error("the setter's own reminder moved when someone else ticked")
	}
}

// The setter gives the task to themself: a reminder that was made for the person who had it comes back to the setter,
// and one the setter made for themself was theirs all along, so both arrive on the setter's own phone.
func TestAssigningTheTaskToMyselfBringsItsRemindersBackToMe(t *testing.T) {
	w := opSetup(t)
	forEd, plain := newID(), newID()
	mustOK(t, push(t, w.s, w.owner,
		w.dOwner.change(merge.TypeReminder, forEd, "task_id", w.task, "remind_at", past(), "for_user", w.editor.ID),
		w.dOwner.change(merge.TypeReminder, plain, "task_id", w.task, "remind_at", past())))
	w.assign(t, w.editor)
	if d, ok := w.due(t, forEd); !ok || d.RecipientID != w.editor.ID {
		t.Fatalf("while Ed has the task it is Ed's: %v %+v", ok, d)
	}
	if d, ok := w.due(t, plain); !ok || d.RecipientID != w.owner.ID {
		t.Fatalf("a reminder made for myself stays mine while Ed has the task: %v %+v", ok, d)
	}
	w.assign(t, w.owner)
	for _, id := range []string{forEd, plain} {
		if d, ok := w.due(t, id); !ok || d.RecipientID != w.owner.ID {
			t.Errorf("after giving the task to myself %s is delivered to me: %v %+v", id, ok, d)
		}
	}
	p, err := w.s.Pull(ctx, w.owner.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entities {
		if e.ID == forEd && mustString(e.Fields["for_user"].Value) != w.owner.ID {
			t.Errorf("the reminder made for Ed now names me, so my phone shows it as mine: %q", mustString(e.Fields["for_user"].Value))
		}
	}
	if d, ok := w.due(t, forEd); ok && d.FromName != "" {
		t.Errorf("my own reminder says it is from someone: %q", d.FromName)
	}
}

// A reminder that names its own setter means "whoever has this task": mine until someone does, theirs from then on.
func TestAReminderMadeWhileNobodyHasTheTaskGoesToWhoeverIsGivenIt(t *testing.T) {
	w := opSetup(t)
	id := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeReminder, id, "task_id", w.task, "remind_at", past(), "for_user", w.owner.ID)))
	if d, ok := w.due(t, id); !ok || d.RecipientID != w.owner.ID || d.FromName != "" {
		t.Fatalf("nobody has the task: it is the setter's, from no one: %v %+v", ok, d)
	}
	w.assign(t, w.editor)
	if d, ok := w.due(t, id); !ok || d.RecipientID != w.editor.ID || d.FromName == "" {
		t.Errorf("given to Ed it is Ed's, and says who from: %v %+v", ok, d)
	}
	w.assign(t, w.owner)
	if d, ok := w.due(t, id); !ok || d.RecipientID != w.owner.ID || d.FromName != "" {
		t.Errorf("taken back it is the setter's again, from no one: %v %+v", ok, d)
	}
}
