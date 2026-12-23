package reminders

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// A reminder made for the person a task is given to is announced to their devices, not the setter's, and says who it is
// from, both the first time and when it is repeated because the task is still not done.
func TestAReminderMadeForTheAssigneeIsAnnouncedToThemAndSaysWhoItIsFrom(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(w.sam, "https://push.example/sam")
	w.subscribe(kim, "https://push.example/kim")
	list, task, rem := uuid.NewString(), uuid.NewString(), uuid.NewString()
	w.push(w.sam,
		w.change(merge.TypeList, list, "name", "Meds"),
		w.change(merge.TypeTask, task, "list_id", list, "parent_id", nil, "title", "Amoxicillin", "position", "V"),
	)
	if err := st.SetMember(ctx, w.sam.ID, list, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	w.push(w.sam,
		w.change(merge.TypeTask, task, "assignee", kim.ID),
		w.change(merge.TypeReminder, rem, "task_id", task, "remind_at", w.now.Add(-time.Minute).UTC().Format(time.RFC3339), "for_user", kim.ID),
	)

	if n := w.pass(); n != 1 {
		t.Fatalf("sent %d, want 1", n)
	}
	got := w.snd.calls[0]
	if got.sub.UserID != kim.ID {
		t.Fatalf("it went to %s, not to the person it is for", got.sub.UserID)
	}
	if !strings.HasPrefix(got.payload.Body, "from Sam · ") || got.payload.Title != "Amoxicillin" {
		t.Errorf("payload = %+v", got.payload)
	}

	// and when it is not done, the repeat goes to her too, still saying who it is from
	if n := w.advance(61 * time.Minute); n != 1 {
		t.Fatalf("no repeat for the person it is for (sent %d)", n)
	}
	rep := w.snd.calls[1]
	if rep.sub.UserID != kim.ID || !strings.HasPrefix(rep.payload.Body, "from Sam · ") || !strings.Contains(rep.payload.Body, "not done yet") {
		t.Errorf("repeat = %+v to %s", rep.payload, rep.sub.UserID)
	}
}
