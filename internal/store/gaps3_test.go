package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/merge"
)

func TestCanonicalURLKeepsWhatItCannotReadAsItWas(t *testing.T) {
	if got := CanonicalURL("http://[::1"); got != "http://[::1" {
		t.Fatalf("got %q", got)
	}
	if got := CanonicalURL("https://example.org/a#top"); got != "https://example.org/a" {
		t.Fatalf("got %q", got)
	}
}

func TestPushingToAListThatIsNotThereIsRefusedNotFailed(t *testing.T) {
	w := newFaultWorld(t)
	res, err := w.s.Push(ctx, w.owner.ID, []merge.Change{w.d.task(newID(), newID(), "orphan", "V", nil)})
	if err != nil || res[0].OK || !strings.Contains(res[0].Error, "list not found") {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestTickingWhatIsAlreadyDoneOrUnderADeletedParentChangesNothing(t *testing.T) {
	w := newFaultWorld(t)
	if err := w.s.CompleteTask(ctx, w.owner.ID, w.list, w.kid); err != nil { // the only child: finishes the parent too
		t.Fatal(err)
	}
	if err := w.s.CompleteTask(ctx, w.owner.ID, w.list, w.kid); err != nil { // again: nothing more to do
		t.Fatal(err)
	}
	other, sub := newID(), newID()
	mustOK(t, push(t, w.s, w.owner, w.d.task(other, w.list, "gone", "Z", nil), w.d.task(sub, w.list, "under gone", "Z", other)))
	mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, other, "deleted", true)))
	if err := w.s.CompleteTask(ctx, w.owner.ID, w.list, sub); err != nil {
		t.Fatal(err)
	}
	if err := w.s.CompleteTask(ctx, w.owner.ID, w.list, newID()); err != ErrNotFound {
		t.Fatalf("an unknown task: %v", err)
	}
}

func TestAReviewListNameIsBounded(t *testing.T) {
	w := newFaultWorld(t)
	_, err := w.s.CaptureSay(ctx, w.owner.ID, SayReq{Text: "add paint to the garage", ReviewList: strings.Repeat("x", 201)})
	if err == nil || !strings.Contains(err.Error(), "200 characters") {
		t.Fatalf("got %v", err)
	}
}

func TestShareSettingsSurviveTheDatabaseFailingMidway(t *testing.T) {
	requireDB(t)
	sweepFaults(t, "share settings", func() func(*Store) error {
		w := newFaultWorld(t)
		if err := w.s.SaveShareSettings(ctx, w.owner.ID, ShareSettings{ListID: w.list}); err != nil {
			t.Fatal(err)
		}
		return func(s *Store) error {
			if _, err := s.ShareSettings(ctx, w.owner.ID); err != nil {
				return err
			}
			return s.SaveShareSettings(ctx, w.owner.ID, ShareSettings{ListID: w.list, Ask: true})
		}
	}, true)
}

// Reminders that cannot be moved with a repeating task are left as they are (and never stop the task being ticked).
func TestTickingARepeatingTaskLeavesRemindersItCannotMoveAlone(t *testing.T) {
	w := newFaultWorld(t)
	rep := newID()
	mustOK(t, push(t, w.s, w.owner, w.d.change(merge.TypeTask, rep, "list_id", w.list, "parent_id", nil, "title", "bins", "position", "Y", "repeat", "weekly", "repeat_every", 1, "due_date", "2026-11-25")))
	already := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local).UTC().Format(time.RFC3339)
	for i, f := range []string{
		`"on_due":{"value":"9","stamp":"0000000000001-0000-srv"}`,                                                                              // not 5 characters
		`"on_due":{"value":"ab:cd","stamp":"0000000000001-0000-srv"}`,                                                                          // not a time
		`"remind_at":{"value":"garbage","stamp":"0000000000001-0000-srv"}`,                                                                     // not a date
		`"on_due":{"value":"09:00","stamp":"0000000000001-0000-srv"},"remind_at":{"value":"` + already + `","stamp":"0000000000001-0000-srv"}`, // already there
	} {
		if _, err := w.s.db.ExecContext(ctx, `INSERT INTO entities(type,id,list_id,owner_id,fields,rev) VALUES('reminder',$1,$2,$3,$4::jsonb,1)`,
			newID(), w.list, w.owner.ID, fmt.Sprintf(`{"task_id":{"value":%q,"stamp":"0000000000001-0000-srv"},%s}`, rep, f)); err != nil {
			t.Fatalf("reminder %d: %v", i, err)
		}
	}
	if err := w.s.CompleteTask(ctx, w.owner.ID, w.list, rep); err != nil {
		t.Fatal(err)
	}
}
