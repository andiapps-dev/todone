package reminders

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// Reported: a reminder on an item under "MRI" was tapped and showed the list. A reminder's notification must open the
// very task it is about, wherever that task sits.
func TestTappingAReminderOpensTheTaskItself(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	list, parent, child, grandchild := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	at := w.now.Add(-time.Minute).UTC().Format(time.RFC3339)
	w.push(w.sam,
		w.change(merge.TypeList, list, "name", "Health"),
		w.change(merge.TypeTask, parent, "list_id", list, "parent_id", nil, "title", "MRI", "position", "V"),
		w.change(merge.TypeTask, child, "list_id", list, "parent_id", parent, "title", "Call the imaging centre", "position", "V"),
		w.change(merge.TypeTask, grandchild, "list_id", list, "parent_id", child, "title", "Ask about contrast", "position", "V"),
	)
	for _, task := range []string{parent, child, grandchild} {
		w.push(w.sam, w.change(merge.TypeReminder, uuid.NewString(), "task_id", task, "remind_at", at))
	}
	if n := w.pass(); n != 3 {
		t.Fatalf("sent %d, want 3", n)
	}
	got := map[string]string{}
	for _, c := range w.snd.calls {
		got[c.payload.Title] = c.payload.URL
	}
	for title, task := range map[string]string{"MRI": parent, "Call the imaging centre": child, "Ask about contrast": grandchild} {
		if want := "/#/l/" + list + "/t/" + task; got[title] != want {
			t.Errorf("%q opens %q, want %q", title, got[title], want)
		}
	}
}
