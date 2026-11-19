package store

import (
	"testing"

	"todone-web-api/internal/merge"
)

// The ordinary offline case: create a task, then edit it, then sync. Both
// changes arrive in ONE push, and the edit names a task that does not exist
// until the create in front of it is applied.
func TestEditOfTaskCreatedInTheSameBatch(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	list, task, sub, rem := newID(), newID(), newID(), newID()

	res := push(t, s, sam,
		d.list(list, "Groceries"),
		d.task(task, list, "Shoprite", "V", nil),
		d.change(merge.TypeTask, task, "title", "Shoprite (weekly)"),                            // edit, no list_id
		d.task(sub, list, "Banana", "V", task),                                                  // subtask of a task created above
		d.change(merge.TypeTask, sub, "completed", true),                                        // edit of that subtask
		d.change(merge.TypeReminder, rem, "task_id", task, "remind_at", "2026-12-01T09:00:00Z"), // reminder on it
		d.change(merge.TypeReminder, rem, "remind_at", nil),                                     // and editing the reminder
	)
	mustOK(t, res)

	r := pull(t, s, sam, nil)
	got := titles(r)
	if got[task] != "Shoprite (weekly)" {
		t.Fatalf("edit lost: title = %q", got[task])
	}
	for _, e := range r.Entities {
		if e.ID == sub && string(e.Fields["completed"].Value) != "true" {
			t.Fatalf("subtask edit lost: %s", e.Fields["completed"].Value)
		}
	}
}

// An edit of an entity that really does not exist anywhere must still be
// refused, so the batch lookup cannot be used to conjure entities.
func TestEditOfUnknownTaskStillRejected(t *testing.T) {
	s := requireDB(t)
	sam := mkUser(t, s, "sam")
	d := newDev(t, "samphone")
	res := push(t, s, sam, d.change(merge.TypeTask, newID(), "title", "ghost"))
	if res[0].OK {
		t.Fatal("update of a nonexistent task accepted")
	}
}

// A same-batch edit must not smuggle a write into a list the user cannot use:
// the create is rejected (no access), so the edit after it must be too.
func TestSameBatchEditInaccessibleListIsRejected(t *testing.T) {
	s := requireDB(t)
	sam, kim := mkUser(t, s, "sam"), mkUser(t, s, "kim")
	ds, dk := newDev(t, "samphone"), newDev(t, "kimphone")
	list, task := newID(), newID()
	mustOK(t, push(t, s, sam, ds.list(list, "Private")))

	res := push(t, s, kim, dk.task(task, list, "Planted", "V", nil), dk.change(merge.TypeTask, task, "title", "Planted 2"))
	if res[0].OK || res[1].OK {
		t.Fatalf("kim wrote into a private list: %+v", res)
	}
	if len(titles(pull(t, s, sam, nil))) != 0 {
		t.Fatal("a task appeared in sam's private list")
	}
}
