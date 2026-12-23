package store

import (
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

// The 1.35.0 one-off points reminders that were made before "whoever has this task" existed at the person who has the
// task now, when they would still fire; it leaves alone what could not matter or would be wrong to change.
func TestExistingRemindersAreMadeForWhoeverHasTheTaskOnce(t *testing.T) {
	w := opSetup(t)
	if _, err := w.s.db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name=$1`, ReminderFollowMarker); err != nil {
		t.Fatal(err)
	}
	future := func() string { return time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339) }
	mk := func(owner User, d *dev, task string, kv ...any) string {
		id := newID()
		mustOK(t, push(t, w.s, owner, d.change(merge.TypeReminder, id, append([]any{"task_id", task}, kv...)...)))
		return id
	}
	other := newID()
	mustOK(t, push(t, w.s, w.owner, w.dOwner.task(other, w.list, "Bins out", "Vz", nil)))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, w.task, "assignee", w.editor.ID)))
	mustOK(t, push(t, w.s, w.owner, w.dOwner.change(merge.TypeTask, other, "assignee", w.owner.ID)))

	live := mk(w.owner, w.dOwner, w.task, "remind_at", future())
	repeating := mk(w.owner, w.dOwner, w.task, "remind_at", past(), "repeat", "daily")
	gone := mk(w.owner, w.dOwner, w.task, "remind_at", past())                       // went off: nothing to deliver
	removed := mk(w.owner, w.dOwner, w.task, "remind_at", future(), "deleted", true) // removed
	mine := mk(w.owner, w.dOwner, other, "remind_at", future())                      // the task is the setter's own
	named := mk(w.owner, w.dOwner, w.task, "remind_at", future(), "for_user", w.helper.ID)

	forUser := func(id string) string {
		for _, e := range pull(t, w.s, w.owner, nil).Entities {
			if e.ID == id {
				return mustString(e.Fields["for_user"].Value)
			}
		}
		return "?"
	}
	rep, err := w.s.RemindersFollowAssignee(ctx)
	if err != nil || !rep.Done || rep.Changed != 2 || rep.Failed != 0 {
		t.Fatalf("report %+v, err %v", rep, err)
	}
	for id, want := range map[string]string{live: w.editor.ID, repeating: w.editor.ID, gone: "", removed: "", mine: "", named: w.helper.ID} {
		if got := forUser(id); got != want {
			t.Errorf("reminder %s is for %q, want %q", id, got, want)
		}
	}
	if d, ok := w.due(t, repeating); !ok || d.RecipientID != w.editor.ID || d.FromName == "" {
		t.Errorf("the repeating one reaches the person who has the task, from the setter: %v %+v", ok, d)
	}
	if rep, err := w.s.RemindersFollowAssignee(ctx); err != nil || rep.Done {
		t.Errorf("it ran again: %+v %v", rep, err)
	}
}
