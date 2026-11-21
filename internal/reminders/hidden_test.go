package reminders

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// Deleting a task hides everything nested under it, however deep. Its reminders must not fire for things the
// person can no longer see, and must fire again if the task is restored.
func TestAReminderOnATaskUnderADeletedTaskDoesNotFire(t *testing.T) {
	for depthDeleted := 1; depthDeleted < merge.MaxTaskDepth; depthDeleted++ {
		w := newWorld(t)
		w.subscribe(w.sam, "https://push.example/phone")
		list := uuid.NewString()
		var ids []string
		cs := []merge.Change{w.change(merge.TypeList, list, "name", "Party")}
		var parent any
		for i := 0; i < merge.MaxTaskDepth; i++ {
			id := uuid.NewString()
			cs = append(cs, w.change(merge.TypeTask, id, "list_id", list, "parent_id", parent, "title", "level", "position", "V"))
			ids = append(ids, id)
			parent = id
		}
		deepest := ids[len(ids)-1]
		cs = append(cs, w.change(merge.TypeReminder, uuid.NewString(), "task_id", deepest, "remind_at", w.now.Add(-time.Minute).UTC().Format(time.RFC3339)))
		w.push(w.sam, cs...)

		w.push(w.sam, w.change(merge.TypeTask, ids[depthDeleted-1], "deleted", true))
		if n := w.pass(); n != 0 {
			t.Fatalf("deleting level %d: a reminder on level %d still fired (%d sends)", depthDeleted, merge.MaxTaskDepth, n)
		}
		w.push(w.sam, w.change(merge.TypeTask, ids[depthDeleted-1], "deleted", false))
		if n := w.pass(); n != 1 {
			t.Fatalf("restoring level %d: the reminder should fire, sent %d", depthDeleted, n)
		}
	}
}
