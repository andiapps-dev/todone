package reminders

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// Wednesday 18 November 2026. New York is on standard time (UTC-5): 07:00 there is 12:00 UTC.
func nyAt(h, m int) time.Time { return time.Date(2026, 11, 18, h+5, m, 0, 0, time.UTC) }

func (w *world) settings(u store.User, over func(*store.Settings)) {
	w.t.Helper()
	s := store.Settings{PushEnabled: true, TZ: "America/New_York", SnoozeMinutes: 10, DigestEnabled: true, DigestTime: "07:00"}
	if over != nil {
		over(&s)
	}
	if err := st.SaveSettings(ctx, u.ID, s); err != nil {
		w.t.Fatal(err)
	}
}

// dueTask makes a task (in a new list owned by `owner` unless `list` is given) due on `due`.
func (w *world) dueTask(owner store.User, list, title, due string, extra ...any) (listID, taskID string) {
	if list == "" {
		list = uuid.NewString()
		w.push(owner, w.change(merge.TypeList, list, "name", "Chores"))
	}
	id := uuid.NewString()
	kv := append([]any{"list_id", list, "parent_id", nil, "title", title, "position", "V", "due_date", due}, extra...)
	w.push(owner, w.change(merge.TypeTask, id, kv...))
	return list, id
}

func digests(w *world) []Payload {
	var out []Payload
	for _, c := range w.snd.calls {
		if c.payload.Tag == "daily-summary" {
			out = append(out, c.payload)
		}
	}
	return out
}

func TestTheMorningSummaryGoesOutAtTheChosenTimeInThePersonsOwnZone(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, nil)
	w.dueTask(w.sam, "", "Pay rent", "2026-11-18")
	w.dueTask(w.sam, "", "Call the vet", "2026-11-18")
	w.dueTask(w.sam, "", "Next week", "2026-11-25")

	w.now = nyAt(6, 59)
	if w.pass() != 0 {
		t.Fatal("sent before 7am")
	}
	w.now = nyAt(7, 0)
	if w.pass() != 1 {
		t.Fatalf("not sent at 7am: %+v", w.snd.calls)
	}
	p := digests(w)[0]
	if p.Title != "2 tasks due today" || p.URL != "/#/today" || p.ID != "" || !strings.Contains(p.Body, "Pay rent") || !strings.Contains(p.Body, "Call the vet") || strings.Contains(p.Body, "Next week") {
		t.Fatalf("payload %+v", p)
	}
	w.now = nyAt(7, 30)
	if w.pass() != 0 {
		t.Fatal("sent twice in one day")
	}
	// The next morning it goes out again.
	w.dueTask(w.sam, "", "Tomorrow's thing", "2026-11-19")
	w.now = nyAt(7, 0).Add(24 * time.Hour)
	if w.pass() != 1 || len(digests(w)) != 2 {
		t.Fatalf("not sent the next morning: %+v", digests(w))
	}
	if got := digests(w)[1].Title; got != "1 task due today" {
		t.Fatalf("title %q", got)
	}
}

func TestEveryoneGetsTheirOwnMorningNotTheServers(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(w.sam, "https://push.example/sam")
	w.subscribe(kim, "https://push.example/kim")
	w.settings(w.sam, nil) // New York
	w.settings(kim, func(s *store.Settings) { s.TZ = "Asia/Tokyo" })
	w.dueTask(w.sam, "", "Sam's", "2026-11-18")
	w.dueTask(kim, "", "Kim's", "2026-11-18") // it is already the 18th in Tokyo at 7am JST (22:00 UTC on the 17th)...

	// 22:00 UTC on the 17th: 07:00 on the 18th in Tokyo, still the evening of the 17th in New York.
	w.now = time.Date(2026, 11, 17, 22, 0, 0, 0, time.UTC)
	w.pass()
	var got []string
	for _, c := range digests(w) {
		got = append(got, c.Body)
	}
	if len(got) != 1 || got[0] != "Kim's" {
		t.Fatalf("only Kim's morning had come: %v", got)
	}
	// And Sam's, 5 hours later, at 7am in New York.
	w.now = nyAt(7, 0)
	w.pass()
	if len(digests(w)) != 2 || digests(w)[1].Body != "Sam's" {
		t.Fatalf("%+v", digests(w))
	}
}

func TestNothingDueMeansNoNotification(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, nil)
	w.dueTask(w.sam, "", "Not today", "2026-11-25")
	w.now = nyAt(7, 5)
	if w.pass() != 0 {
		t.Fatal("a summary with nothing in it was sent")
	}
	// It is a morning summary: something that becomes due later that day does not trigger a late one.
	w.dueTask(w.sam, "", "Added at 9", "2026-11-18")
	w.now = nyAt(9, 0)
	if w.pass() != 0 {
		t.Fatal("a late summary was sent after the morning had passed")
	}
}

func TestOverdueIsMentionedAndALongDayIsShortened(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, nil)
	for _, n := range []string{"A", "B", "C", "D", "E"} {
		w.dueTask(w.sam, "", n, "2026-11-18")
	}
	w.dueTask(w.sam, "", "Late one", "2026-11-10")
	w.now = nyAt(7, 0)
	w.pass()
	p := digests(w)[0]
	if p.Title != "5 tasks due today" || !strings.Contains(p.Body, "and 3 more") || !strings.Contains(p.Body, "(1 overdue)") {
		t.Fatalf("%+v", p)
	}

	// Only overdue: it says so.
	w2 := newWorld(t)
	w2.subscribe(w2.sam, "https://push.example/phone")
	w2.settings(w2.sam, nil)
	w2.dueTask(w2.sam, "", "Old", "2026-11-01")
	w2.now = nyAt(7, 0)
	w2.pass()
	if got := digests(w2)[0]; got.Title != "1 task overdue" || got.Body != "Old" {
		t.Fatalf("%+v", got)
	}
}

func TestTheSummaryRespectsTheSettingsAndAMissedMorning(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.dueTask(w.sam, "", "Thing", "2026-11-18")

	w.settings(w.sam, func(s *store.Settings) { s.DigestEnabled = false })
	w.now = nyAt(7, 30)
	if w.pass() != 0 {
		t.Fatal("sent with the summary switched off")
	}
	w.settings(w.sam, func(s *store.Settings) { s.PushEnabled = false })
	if w.pass() != 0 {
		t.Fatal("sent with notifications off")
	}
	// A different time.
	w.settings(w.sam, func(s *store.Settings) { s.DigestTime = "06:30" })
	w.now = nyAt(6, 29)
	if w.pass() != 0 {
		t.Fatal("early")
	}
	w.now = nyAt(6, 30)
	if w.pass() != 1 {
		t.Fatal("not at the chosen time")
	}

	// The server was down all morning: it does not send "today" at lunchtime.
	w2 := newWorld(t)
	w2.subscribe(w2.sam, "https://push.example/phone")
	w2.settings(w2.sam, nil)
	w2.dueTask(w2.sam, "", "Thing", "2026-11-18")
	w2.now = nyAt(12, 0)
	if w2.pass() != 0 {
		t.Fatal("a summary five hours late was sent")
	}
}

func TestQuietHoursHoldTheSummaryUntilTheyEnd(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, func(s *store.Settings) { s.QuietStart, s.QuietEnd = "22:00", "08:00" })
	w.dueTask(w.sam, "", "Thing", "2026-11-18")
	w.now = nyAt(7, 30)
	if w.pass() != 0 {
		t.Fatal("sent during quiet hours")
	}
	w.now = nyAt(8, 0)
	if w.pass() != 1 {
		t.Fatal("not sent when quiet hours ended")
	}
}

func TestOnlyYourOwnVisibleTasksAreInYourSummary(t *testing.T) {
	w := newWorld(t)
	kim := w.user("kim")
	w.subscribe(kim, "https://push.example/kim")
	w.settings(kim, nil)
	w.settings(w.sam, nil)

	// Sam's private list: Kim must never hear of it.
	w.dueTask(w.sam, "", "Sam private", "2026-11-18")
	// A shared list.
	shared := uuid.NewString()
	w.push(w.sam, w.change(merge.TypeList, shared, "name", "Family"))
	if err := st.SetMember(ctx, w.sam.ID, shared, kim.ID, "editor"); err != nil {
		t.Fatal(err)
	}
	w.dueTask(w.sam, shared, "Unassigned", "2026-11-18")
	w.dueTask(w.sam, shared, "For Kim", "2026-11-18", "assignee", kim.ID)
	w.dueTask(w.sam, shared, "For Sam", "2026-11-18", "assignee", w.sam.ID)
	_, done := w.dueTask(w.sam, shared, "Finished", "2026-11-18")
	w.push(w.sam, w.change(merge.TypeTask, done, "completed", true))
	_, gone := w.dueTask(w.sam, shared, "Deleted", "2026-11-18")
	w.push(w.sam, w.change(merge.TypeTask, gone, "deleted", true))
	// A subtask whose parent was deleted is out of sight too.
	parent := uuid.NewString()
	w.push(w.sam, w.change(merge.TypeTask, parent, "list_id", shared, "parent_id", nil, "title", "Parent", "position", "W"))
	sub := uuid.NewString()
	w.push(w.sam, w.change(merge.TypeTask, sub, "list_id", shared, "parent_id", parent, "title", "Under deleted", "position", "V", "due_date", "2026-11-18"))
	w.push(w.sam, w.change(merge.TypeTask, parent, "deleted", true))

	tasks, err := st.DigestTasks(ctx, kim.ID, "2026-11-18")
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, d := range tasks {
		titles = append(titles, d.Title)
	}
	// On a shared list only what has her name on it: an unassigned chore is nobody's morning.
	want := map[string]bool{"For Kim": true}
	if len(titles) != len(want) {
		t.Fatalf("Kim sees %v", titles)
	}
	for _, x := range titles {
		if !want[x] {
			t.Fatalf("Kim sees %v", titles)
		}
	}
	mine, _ := st.DigestTasks(ctx, w.sam.ID, "2026-11-18")
	var m []string
	for _, d := range mine {
		m = append(m, d.Title)
	}
	wantSam := map[string]bool{"Sam private": true, "For Sam": true} // owning the shared list makes no difference
	if len(m) != len(wantSam) {
		t.Fatalf("Sam sees %v", m)
	}
	for _, x := range m {
		if !wantSam[x] {
			t.Fatalf("Sam sees %v", m)
		}
	}
}

func TestAFailedSendIsRetriedAndAGoneDeviceIsDropped(t *testing.T) {
	w := newWorld(t)
	w.subscribe(w.sam, "https://push.example/phone")
	w.settings(w.sam, nil)
	w.dueTask(w.sam, "", "Thing", "2026-11-18")
	w.snd.status["https://push.example/phone"] = 503
	w.now = nyAt(7, 0)
	if w.pass() != 0 {
		t.Fatal("counted a failed send")
	}
	w.snd.status["https://push.example/phone"] = 201
	w.now = nyAt(7, 1)
	if w.pass() != 1 {
		t.Fatal("did not retry after a busy push service")
	}
	if w.pass() != 0 {
		t.Fatal("sent again once it had gone")
	}
}

func TestDigestPayloadWording(t *testing.T) {
	mk := func(due string, titles ...string) []store.DigestTask {
		var out []store.DigestTask
		for _, x := range titles {
			out = append(out, store.DigestTask{Title: x, Due: due})
		}
		return out
	}
	cases := []struct {
		tasks       []store.DigestTask
		title, body string
	}{
		{mk("2026-11-18", "A"), "1 task due today", "A"},
		{mk("2026-11-18", "A", "B", "C"), "3 tasks due today", "A · B · C"},
		{mk("2026-11-18", "A", "B", "C", "D"), "4 tasks due today", "A · B · C and 1 more"},
		{mk("2026-11-01", "Old", "Older"), "2 tasks overdue", "Old · Older"},
		{append(mk("2026-11-01", "Old"), mk("2026-11-18", "New")...), "1 task due today", "New · Old (1 overdue)"},
	}
	for _, c := range cases {
		p := DigestPayload(c.tasks, "2026-11-18")
		if p.Title != c.title || p.Body != c.body || p.Tag != "daily-summary" || p.URL != "/#/today" {
			t.Errorf("%+v -> %+v", c.tasks, p)
		}
	}
}
