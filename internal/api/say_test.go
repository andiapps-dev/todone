package api

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"todone-web-api/internal/store"
)

type sayRes struct {
	Message      string
	ListID       string
	ListName     string
	ParentID     string
	ParentTitle  string
	Tasks        []store.SayTask
	Duplicate    bool
	Unfound      string
	Review       bool
	ReviewTaskID string
	Due          string
	RemindAt     string
	Repeat       string
}

func (e *env) say(tok string, body map[string]any) (int, sayRes) {
	e.t.Helper()
	r := e.bearer(tok, "POST", "/api/capture/say", body)
	var out sayRes
	_ = jsonUnmarshal(r.body, &out)
	return r.code, out
}

type taskRow struct{ ID, Title, Parent, List, Pos string }

// tasksOf lists the live tasks of a list as the person sees them after syncing.
func (p *person) tasksOf(list string) []taskRow {
	p.e.t.Helper()
	var out []taskRow
	for _, en := range p.pull(nil).Entities {
		if en.Type != "task" || en.ListID != list {
			continue
		}
		var del bool
		var parent *string
		var title, pos string
		_ = jsonUnmarshal(en.Fields["deleted"].Value, &del)
		_ = jsonUnmarshal(en.Fields["parent_id"].Value, &parent)
		_ = jsonUnmarshal(en.Fields["title"].Value, &title)
		_ = jsonUnmarshal(en.Fields["position"].Value, &pos)
		if del {
			continue
		}
		row := taskRow{ID: en.ID, Title: title, List: list, Pos: pos}
		if parent != nil {
			row.Parent = *parent
		}
		out = append(out, row)
	}
	return out
}

// ordered returns titles of the rows under a parent ("" = top level), in position order.
func ordered(rows []taskRow, parent string) []string {
	var sel []taskRow
	for _, r := range rows {
		if r.Parent == parent {
			sel = append(sel, r)
		}
	}
	for i := range sel {
		for j := i + 1; j < len(sel); j++ {
			if sel[j].Pos < sel[i].Pos {
				sel[i], sel[j] = sel[j], sel[i]
			}
		}
	}
	var out []string
	for _, r := range sel {
		out = append(out, r.Title)
	}
	return out
}

func eq(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

func TestYourExampleAddToTheGroceriesList(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	sam.newList("Home")
	sam.addTask(groc, "Shoprite")

	code, r := e.say(tok, map[string]any{"text": "Add milk, eggs and bread to groceries"})
	if code != 201 || r.ListID != groc || r.ParentID != "" || len(r.Tasks) != 3 || r.Message != "Added 3 items (milk; eggs; bread) to Groceries." {
		t.Fatalf("%d %+v", code, r)
	}
	rows := sam.tasksOf(groc)
	if got := ordered(rows, ""); !eq(got, []string{"milk", "eggs", "bread", "Shoprite"}) {
		t.Fatalf("top level = %v: the three go above what was there, in the order said", got)
	}
}

func TestYourExampleAddToATaskWithinAList(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "Shoprite")
	sam.addTask(groc, "Costco")

	code, r := e.say(tok, map[string]any{"text": "Add milk, eggs and bread to shoprite groceries"})
	if code != 201 || r.ListID != groc || r.ParentID != shop || r.ParentTitle != "Shoprite" || r.Message != "Added 3 items (milk; eggs; bread) to Groceries › Shoprite." {
		t.Fatalf("%d %+v", code, r)
	}
	rows := sam.tasksOf(groc)
	if got := ordered(rows, shop); !eq(got, []string{"milk", "eggs", "bread"}) {
		t.Fatalf("subtasks of Shoprite = %v", got)
	}
	if got := ordered(rows, ""); len(got) != 2 {
		t.Fatalf("the items must not also appear at the top level: %v", got)
	}
	// Saying it again adds to the top of Shoprite's list, above what is there.
	e.say(tok, map[string]any{"text": "add butter to groceries shoprite"})
	if got := ordered(sam.tasksOf(groc), shop); !eq(got, []string{"butter", "milk", "eggs", "bread"}) {
		t.Fatalf("after a second add: %v", got)
	}
}

func TestWhenNoListIsNamedItGoesToTheDefaultListWhichIsMadeOnce(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	_, r1 := e.say(tok, map[string]any{"text": "call mom", "defaultList": "Inbox"})
	_, r2 := e.say(tok, map[string]any{"text": "buy stamps", "defaultList": "inbox"})
	if r1.ListName != "Inbox" || r2.ListID != r1.ListID {
		t.Fatalf("default list: %+v / %+v", r1, r2)
	}
	if got := ordered(sam.tasksOf(r1.ListID), ""); !eq(got, []string{"buy stamps", "call mom"}) {
		t.Fatalf("%v", got)
	}
	// With no default given it is "Inbox".
	_, r3 := e.say(tok, map[string]any{"text": "water plants"})
	if r3.ListID != r1.ListID {
		t.Fatalf("no defaultList should mean Inbox: %+v", r3)
	}
}

type reminderRow struct {
	TaskID   string
	RemindAt time.Time
}

func (p *person) remindersFor(task string) []reminderRow {
	p.e.t.Helper()
	var out []reminderRow
	for _, en := range p.pull(nil).Entities {
		if en.Type != "reminder" {
			continue
		}
		var tid, at string
		var del bool
		_ = jsonUnmarshal(en.Fields["task_id"].Value, &tid)
		_ = jsonUnmarshal(en.Fields["remind_at"].Value, &at)
		_ = jsonUnmarshal(en.Fields["deleted"].Value, &del)
		if tid != task || del {
			continue
		}
		t, _ := time.Parse(time.RFC3339, at)
		out = append(out, reminderRow{tid, t})
	}
	return out
}

func (p *person) description(id string) string {
	p.e.t.Helper()
	for _, en := range p.pull(nil).Entities {
		if en.ID == id {
			var d string
			_ = jsonUnmarshal(en.Fields["description"].Value, &d)
			return d
		}
	}
	return ""
}

func (p *person) listNamed(tok string, name string) (string, bool) {
	var ls struct{ Lists []store.CaptureTarget }
	p.e.bearer(tok, "GET", "/api/capture/targets", nil).json(p.e.t, &ls)
	for _, l := range ls.Lists {
		if strings.EqualFold(l.Name, name) {
			return l.ID, true
		}
	}
	return "", false
}

func TestWhatCannotBePlacedGoesToReviewWithANoteAndAReminder(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")

	before := time.Now()
	code, r := e.say(tok, map[string]any{"text": "add paint and brushes and tape to the garage list"})
	if code != 201 || !r.Review || r.ReviewTaskID == "" || r.ListName != "Inbox" || r.ParentID != r.ReviewTaskID || len(r.Tasks) != 3 {
		t.Fatalf("%d %+v", code, r)
	}
	if !strings.Contains(r.Message, "couldn't match “the garage list”") || !strings.Contains(r.Message, "remind you in 5 minutes") {
		t.Fatalf("message %q", r.Message)
	}
	// Nothing was invented or guessed: no garage list, nothing in Groceries; the note goes in the Inbox, under To review.
	if _, ok := sam.listNamed(tok, "garage"); ok {
		t.Fatal("a list was invented from a mis-heard name")
	}
	if got := sam.tasksOf(groc); len(got) != 0 {
		t.Fatalf("something was guessed into Groceries: %v", got)
	}
	if cat := sam.categoryOf(r.ReviewTaskID); cat != "To review" {
		t.Fatalf("the review note is in category %q, want To review", cat)
	}

	review := r.ListID
	rows := sam.tasksOf(review)
	if got := ordered(rows, ""); len(got) != 1 || got[0] != "Review: add paint and brushes and tape to the garage list" {
		t.Fatalf("review list top level: %v", got)
	}
	if got := ordered(rows, r.ReviewTaskID); !eq(got, []string{"paint", "brushes", "tape"}) {
		t.Fatalf("items under the review task: %v", got)
	}
	note := sam.description(r.ReviewTaskID)
	for _, want := range []string{"Heard: “add paint and brushes and tape to the garage list”", "Understood as: paint; brushes; tape", "Problem: I could not match “the garage list”", "What I did: I put the items under this task"} {
		if !strings.Contains(note, want) {
			t.Errorf("note lacks %q:\n%s", want, note)
		}
	}
	rem := sam.remindersFor(r.ReviewTaskID)
	if len(rem) != 1 {
		t.Fatalf("%d reminders on the review task, want 1", len(rem))
	}
	if d := rem[0].RemindAt.Sub(before); d < 4*time.Minute+30*time.Second || d > 5*time.Minute+30*time.Second {
		t.Fatalf("reminder is %v from now, want about 5 minutes", d)
	}

	// A second doubtful add reuses the same review list.
	_, r2 := e.say(tok, map[string]any{"text": "add nails to the shed list"})
	if r2.ListID != review {
		t.Fatalf("a second review made another list: %+v", r2)
	}
	if got := ordered(sam.tasksOf(review), ""); len(got) != 2 {
		t.Fatalf("review tasks: %v", got)
	}
}

func TestAClosebutNotExactMatchIsPlacedAndFlagged(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "Shoprite")

	code, r := e.say(tok, map[string]any{"text": "add milk and eggs and bread to shoprit groceries"})
	if code != 201 || !r.Review || r.ParentID != shop || r.ListID != groc {
		t.Fatalf("%d %+v", code, r)
	}
	if got := ordered(sam.tasksOf(groc), shop); !eq(got, []string{"milk", "eggs", "bread"}) {
		t.Fatalf("placed under Shoprite: %v", got)
	}
	review, ok := sam.listNamed(tok, "Inbox")
	if !ok {
		t.Fatal("no review list for a guess")
	}
	rows := sam.tasksOf(review)
	if got := ordered(rows, ""); len(got) != 1 || !strings.HasPrefix(got[0], "Review: add milk") {
		t.Fatalf("review: %v", got)
	}
	if got := ordered(rows, rows[0].ID); len(got) != 0 {
		t.Fatalf("a placed guess must not be duplicated under the review task: %v", got)
	}
	note := sam.description(rows[0].ID)
	if !strings.Contains(note, "was not an exact match") || !strings.Contains(note, "Groceries › Shoprite") || !strings.Contains(note, "move them") {
		t.Fatalf("note:\n%s", note)
	}
	if len(sam.remindersFor(rows[0].ID)) != 1 {
		t.Fatal("no reminder to check the guess")
	}
}

func TestAnExactMatchMakesNoFuss(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	sam.addTask(groc, "Shoprite")
	for _, s := range []string{"add milk, eggs and bread to groceries", "add milk to shoprite groceries", "put eggs in the groceries list"} {
		_, r := e.say(tok, map[string]any{"text": s})
		if r.Review || r.ReviewTaskID != "" || strings.Contains(r.Message, "remind") {
			t.Fatalf("%q was flagged: %+v", s, r)
		}
	}
	if _, ok := sam.listNamed(tok, "Inbox"); ok {
		t.Fatal("a review list was made when nothing needed review")
	}
}

func TestTwoEqualMatchesAreNeverGuessedBetween(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	a, b := sam.newList("Groceries"), sam.newList("Home")
	sam.addTask(a, "Costco")
	sam.addTask(b, "Costco")
	code, r := e.say(tok, map[string]any{"text": "add eggs to costco"})
	if code != 201 || !r.Review || r.ListName != "Inbox" || !strings.Contains(r.Message, "More than one list or task fits “costco”") {
		t.Fatalf("%d %+v", code, r)
	}
	for _, l := range []string{a, b} {
		for _, row := range sam.tasksOf(l) {
			if row.Parent != "" {
				t.Fatalf("eggs were guessed into %s", l)
			}
		}
	}
}

func TestANoteIsMadeWhenItWasUnsureHowToSplit(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	sentence := "add remind me, when I get home, to call the dentist about the appointment to groceries"
	code, r := e.say(tok, map[string]any{"text": sentence})
	if code != 201 || !r.Review || r.ListID != groc || len(r.Tasks) != 1 {
		t.Fatalf("%d %+v", code, r)
	}
	review, _ := sam.listNamed(tok, "Inbox")
	rows := sam.tasksOf(review)
	if len(rows) != 1 || !strings.Contains(sam.description(rows[0].ID), "one task or several") {
		t.Fatalf("review rows %v", rows)
	}
}

func TestASentenceSaidTwiceIsAddedOnce(t *testing.T) {
	// The queue on the phone/watch may resend a sentence whose reply was lost.
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	body := map[string]any{"text": "add milk, eggs and bread to groceries", "id": "1111aaaa-2222-4333-8444-5555bbbbcccc"}
	c1, r1 := e.say(tok, body)
	c2, r2 := e.say(tok, body)
	if c1 != 201 || c2 != 200 || !r2.Duplicate || len(r2.Tasks) != 3 || r2.ListID != groc {
		t.Fatalf("first %d %+v, second %d %+v", c1, r1, c2, r2)
	}
	if got := ordered(sam.tasksOf(groc), ""); len(got) != 3 {
		t.Fatalf("%d tasks after a retry, want 3: %v", len(got), got)
	}
	// Another person cannot use someone else's sentence id to probe.
	kim := e.signIn("kim")
	kt := kim.mintToken("k")
	if code, _ := e.say(kt, map[string]any{"text": "add milk, eggs and bread to inbox", "id": "1111aaaa-2222-4333-8444-5555bbbbcccc"}); code != 201 {
		// A different sentence id mapping is not a collision for Kim: ids derive from the sentence id, so the
		// same id from Kim would collide with Sam's first task. That must be refused, not merged.
		if code != 400 {
			t.Fatalf("kim reusing sam's sentence id: %d", code)
		}
	}
}

func TestARetryOfADoubtfulAddMakesOneReviewAndOneReminder(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	body := map[string]any{"text": "add paint and brushes and tape to the garage list", "id": "2222aaaa-3333-4444-8555-6666bbbbcccc"}
	_, r1 := e.say(tok, body)
	code, r2 := e.say(tok, body)
	if code != 200 || !r2.Duplicate || r2.ReviewTaskID != r1.ReviewTaskID {
		t.Fatalf("retry: %d %+v (first %+v)", code, r2, r1)
	}
	review, _ := sam.listNamed(tok, "Inbox")
	rows := sam.tasksOf(review)
	if got := ordered(rows, ""); len(got) != 1 {
		t.Fatalf("%d review tasks after a retry: %v", len(got), got)
	}
	if got := ordered(rows, r1.ReviewTaskID); len(got) != 3 {
		t.Fatalf("subtasks after a retry: %v", got)
	}
	if n := len(sam.remindersFor(r1.ReviewTaskID)); n != 1 {
		t.Fatalf("%d reminders after a retry, want 1", n)
	}
}

func TestOnlyListsYouMayEditAreTargets(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	family := sam.newList("Family")
	sam.share(family, kim, "viewer")
	kt := kim.mintToken("k")
	code, r := e.say(kt, map[string]any{"text": "add milk to family"})
	if code != 201 || r.ListID == family || r.Unfound != "family" || !r.Review {
		t.Fatalf("a viewer must not write to a read-only list, and it is flagged: %d %+v", code, r)
	}
	if got := sam.tasksOf(family); len(got) != 0 {
		t.Fatalf("something was added to the read-only list: %v", got)
	}
	// An editor may.
	lee := e.signIn("lee")
	sam.share(family, lee, "editor")
	_, r = e.say(lee.mintToken("l"), map[string]any{"text": "add milk to family"})
	if r.ListID != family {
		t.Fatalf("editor: %+v", r)
	}
}

func TestSayRefusesNothingAndNonsense(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	sam.newList("Groceries")
	for name, body := range map[string]map[string]any{
		"empty":            {"text": ""},
		"blank":            {"text": "   "},
		"only a verb":      {"text": "add"},
		"no items":         {"text": "add to groceries"},
		"bad id":           {"text": "milk", "id": "not-a-uuid"},
		"too long":         {"text": strings.Repeat("x", 2500)},
		"a nul character":  {"text": "milk\x00"},
		"an unknown field": {"text": "milk", "nope": 1},
	} {
		if code, _ := e.say(tok, body); code != 400 {
			t.Errorf("%s accepted: %d", name, code)
		}
	}
	// And it needs a token or a session like every capture route.
	if r := e.raw("", "POST", "/api/capture/say", map[string]any{"text": "milk"}); r.code != 401 {
		t.Errorf("no credentials: %d", r.code)
	}
}

func TestCommasTheRecognizerLeftOutAreFoundFromWhatYouAlreadyUse(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "Shoprite")
	// Teach it the names by using them once with commas.
	e.say(tok, map[string]any{"text": "add paper towel, toilet paper to shoprite groceries"})
	before := len(sam.tasksOf(groc))

	code, r := e.say(tok, map[string]any{"text": "add paper towel toilet paper to shoprite groceries"})
	if code != 201 || len(r.Tasks) != 2 || r.Review || r.ParentID != shop {
		t.Fatalf("%d %+v: two known names run together should be two items, with no fuss", code, r)
	}
	if got := len(sam.tasksOf(groc)) - before; got != 2 {
		t.Fatalf("%d new tasks, want 2", got)
	}
	// Something new that merely contains a known word is not split.
	_, r = e.say(tok, map[string]any{"text": "add paper plates to shoprite groceries"})
	if len(r.Tasks) != 1 || r.Tasks[0].Title != "paper plates" {
		t.Fatalf("%+v", r.Tasks)
	}
}

func TestYourSentencesAsTheyAreActuallySpoken(t *testing.T) {
	// No commas, as a recognizer delivers them.
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	shop := sam.addTask(groc, "ShopRite")

	code, r := e.say(tok, map[string]any{"text": "Add milk eggs and bread to groceries"})
	if code != 201 || r.ListID != groc || len(r.Tasks) != 3 || r.Review || r.Message != "Added 3 items (milk; eggs; bread) to Groceries." {
		t.Fatalf("%d %+v", code, r)
	}
	code, r = e.say(tok, map[string]any{"text": "Add paper towel toilet paper to shoprite groceries"})
	if code != 201 || r.ParentID != shop || len(r.Tasks) != 2 || r.Review || r.Message != "Added 2 items (paper towel; toilet paper) to Groceries › ShopRite." {
		t.Fatalf("%d %+v", code, r)
	}
	if got := ordered(sam.tasksOf(groc), shop); !eq(got, []string{"paper towel", "toilet paper"}) {
		t.Fatalf("under ShopRite: %v", got)
	}
	// "salt and pepper" is one thing; a made-up run of words it cannot tell is kept whole and flagged.
	_, r = e.say(tok, map[string]any{"text": "add salt and pepper to groceries"})
	if len(r.Tasks) != 1 || r.Tasks[0].Title != "salt and pepper" || r.Review {
		t.Fatalf("%+v", r)
	}
	_, r = e.say(tok, map[string]any{"text": "add widget gizmo doohickey thingamajig to groceries"})
	if len(r.Tasks) != 1 || !r.Review || !strings.Contains(sam.description(r.ReviewTaskID), "one item or several") {
		t.Fatalf("%+v", r)
	}
}

// ---- dates and reminders ----

// fixedNow pins the server's clock to Wednesday 18 November 2026, 3:00 PM in New York.
func fixedNow(t *testing.T) time.Time {
	ny, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 11, 18, 15, 0, 0, 0, ny)
	testStore.SetSpokenClock(func() time.Time { return now }) // only what "tomorrow" means; real timestamps stay real
	t.Cleanup(func() { testStore.SetSpokenClock(nil) })
	return now
}

func (p *person) dueOf(id string) string {
	p.e.t.Helper()
	for _, en := range p.pull(nil).Entities {
		if en.ID == id {
			var d string
			_ = jsonUnmarshal(en.Fields["due_date"].Value, &d)
			return d
		}
	}
	return ""
}

func TestYourDateExamplesAsSpoken(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")

	code, r := e.say(tok, map[string]any{"text": "Add call mom on friday at 9AM", "tz": "America/New_York"})
	if code != 201 || r.Review || len(r.Tasks) != 1 || r.Tasks[0].Title != "call mom" || r.ListName != "Inbox" {
		t.Fatalf("%d %+v", code, r)
	}
	if r.Message != "Added “call mom” to Inbox. Due Fri Nov 20, reminder at 9:00 AM." {
		t.Fatalf("message %q", r.Message)
	}
	id := r.Tasks[0].ID
	if sam.dueOf(id) != "2026-11-20" {
		t.Fatalf("due = %q", sam.dueOf(id))
	}
	rem := sam.remindersFor(id)
	if len(rem) != 1 || rem[0].RemindAt.UTC().Format(time.RFC3339) != "2026-11-20T14:00:00Z" {
		t.Fatalf("reminders %+v (9am New York on a November Friday is 14:00 UTC)", rem)
	}

	code, r = e.say(tok, map[string]any{"text": "Add check grocery list tonight at 6PM", "tz": "America/New_York"})
	if code != 201 || r.Review || r.Tasks[0].Title != "check grocery list" || r.Due != "2026-11-18" || r.RemindAt != "2026-11-18T23:00:00Z" {
		t.Fatalf("%d %+v", code, r)
	}
	if got := sam.remindersFor(r.Tasks[0].ID); len(got) != 1 {
		t.Fatalf("%d reminders", len(got))
	}
}

func TestADateAndAListTogether(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	groc := sam.newList("Groceries")
	code, r := e.say(tok, map[string]any{"text": "Add milk eggs and bread to groceries tomorrow at 5pm", "tz": "America/New_York"})
	if code != 201 || r.ListID != groc || len(r.Tasks) != 3 || r.Review || r.Due != "2026-11-19" || r.RemindAt != "2026-11-19T22:00:00Z" {
		t.Fatalf("%d %+v", code, r)
	}
	for _, tk := range r.Tasks {
		if sam.dueOf(tk.ID) != "2026-11-19" || len(sam.remindersFor(tk.ID)) != 1 {
			t.Fatalf("%s lacks its due date or reminder", tk.Title)
		}
	}
	if !strings.HasSuffix(r.Message, "Due Thu Nov 19, reminder at 5:00 PM.") {
		t.Fatalf("message %q", r.Message)
	}
	// A date alone is a due date and no reminder.
	_, r = e.say(tok, map[string]any{"text": "add paper towel to groceries by friday", "tz": "America/New_York"})
	if r.Due != "2026-11-20" || r.RemindAt != "" || len(sam.remindersFor(r.Tasks[0].ID)) != 0 {
		t.Fatalf("%+v", r)
	}
	if !strings.HasSuffix(r.Message, "Due Fri Nov 20.") {
		t.Fatalf("message %q", r.Message)
	}
}

func TestTheTimeIsReadInTheDevicesZone(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	_, ny := e.say(tok, map[string]any{"text": "call mom tomorrow at 9am", "tz": "America/New_York"})
	_, la := e.say(tok, map[string]any{"text": "call dad tomorrow at 9am", "tz": "America/Los_Angeles"})
	if ny.RemindAt != "2026-11-19T14:00:00Z" || la.RemindAt != "2026-11-19T17:00:00Z" {
		t.Fatalf("ny %s la %s", ny.RemindAt, la.RemindAt)
	}
	// A zone that does not exist is ignored (the server's is used), not an error.
	if code, _ := e.say(tok, map[string]any{"text": "call kim tomorrow at 9am", "tz": "Not/AZone"}); code != 201 {
		t.Fatalf("bad zone: %d", code)
	}
}

func TestADateOrTimeItWasUnsureOfIsFlaggedForReview(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")

	// No AM/PM: placed with the next time it comes round, and flagged.
	code, r := e.say(tok, map[string]any{"text": "add call mom at 6", "tz": "America/New_York"})
	if code != 201 || !r.Review || r.RemindAt != "2026-11-18T23:00:00Z" {
		t.Fatalf("%d %+v", code, r)
	}
	if note := sam.description(r.ReviewTaskID); !strings.Contains(note, "No AM or PM was given for “at 6”; I used 6:00 PM.") {
		t.Fatalf("review note: %q", note)
	}
	// A time that has already passed today: a due date but no reminder, flagged.
	_, r = e.say(tok, map[string]any{"text": "add pay rent today at 9am", "tz": "America/New_York"})
	if !r.Review || r.Due != "2026-11-18" || r.RemindAt != "" {
		t.Fatalf("%+v", r)
	}
	// "next friday" is read one way, said, and flagged.
	_, r = e.say(tok, map[string]any{"text": "add pay bill next friday", "tz": "America/New_York"})
	if !r.Review || r.Due != "2026-11-27" || !strings.Contains(r.Message, "Due Fri Nov 27") {
		t.Fatalf("%+v", r)
	}
	// Exact times are not flagged.
	_, r = e.say(tok, map[string]any{"text": "add pay rent tomorrow at 9:30 AM", "tz": "America/New_York"})
	if r.Review {
		t.Fatalf("an exact time must not be flagged: %+v", r)
	}
}

func TestAListNamedLikeADateIsNotReadAsOne(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	plans := sam.newList("Monday plans")
	code, r := e.say(tok, map[string]any{"text": "add eggs to Monday plans on tuesday at 5pm", "tz": "America/New_York"})
	if code != 201 || r.ListID != plans || r.Due != "2026-11-24" || r.RemindAt != "2026-11-24T22:00:00Z" || r.Review {
		t.Fatalf("%d %+v", code, r)
	}
}

func TestARetryOfADatedSentenceMakesOneReminder(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	body := map[string]any{"text": "add call mom on friday at 9am", "tz": "America/New_York", "id": "3333aaaa-4444-4555-8666-7777bbbbcccc"}
	_, r1 := e.say(tok, body)
	code, r2 := e.say(tok, body)
	if code != 200 || !r2.Duplicate {
		t.Fatalf("%d %+v", code, r2)
	}
	if n := len(sam.remindersFor(r1.Tasks[0].ID)); n != 1 {
		t.Fatalf("%d reminders after a retry", n)
	}
}

func TestSayNeedsSomethingBesidesADate(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	if code, _ := e.say(tok, map[string]any{"text": "tomorrow at 5pm", "tz": "America/New_York"}); code != 400 {
		t.Fatalf("a date with nothing to do: %d", code)
	}
}

func TestASpokenRepeatMakesARepeatingTask(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")

	code, r := e.say(tok, map[string]any{"text": "Add take out the bins every tuesday", "tz": "America/New_York"})
	if code != 201 || len(r.Tasks) != 1 || r.Tasks[0].Title != "take out the bins" || r.Repeat != "weekly" {
		t.Fatalf("%d %+v", code, r)
	}
	id := r.Tasks[0].ID
	if sam.dueOf(id) != "2026-11-24" {
		t.Fatalf("due = %q (the first Tuesday)", sam.dueOf(id))
	}
	for _, en := range sam.pull(nil).Entities {
		if en.ID != id {
			continue
		}
		if string(en.Fields["repeat"].Value) != `"weekly"` || string(en.Fields["repeat_every"].Value) != "1" || string(en.Fields["repeat_days"].Value) != "[2]" {
			t.Fatalf("fields %+v", en.Fields)
		}
	}
}

// categoryOf is the name of the category a task is in ("" for none).
func (p *person) categoryOf(task string) string {
	p.e.t.Helper()
	pr := p.pull(nil)
	var id string
	for _, en := range pr.Entities {
		if en.Type == "task" && en.ID == task {
			var v any
			_ = jsonUnmarshal(en.Fields["category_id"].Value, &v)
			id, _ = v.(string)
		}
	}
	for _, en := range pr.Entities {
		if en.Type == "category" && en.ID == id && id != "" {
			var n string
			_ = jsonUnmarshal(en.Fields["name"].Value, &n)
			return n
		}
	}
	return ""
}

func (p *person) categoryCount(list, name string) int {
	p.e.t.Helper()
	n := 0
	for _, en := range p.pull(nil).Entities {
		if en.Type != "category" || en.ListID != list {
			continue
		}
		var nm string
		var del bool
		_ = jsonUnmarshal(en.Fields["name"].Value, &nm)
		_ = jsonUnmarshal(en.Fields["deleted"].Value, &del)
		if nm == name && !del {
			n++
		}
	}
	return n
}

// Where a doubtful add's note goes: the Inbox under To review (both made if missing), never a new "Needs review" list,
// unless the person still has such a list or the caller names one.
func TestADoubtfulAddsNoteGoesToTheInboxUnderToReview(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	inbox := sam.newList("Inbox")
	for i := 0; i < 2; i++ { // twice: the category is made once, not once per note
		_, r := e.say(tok, map[string]any{"text": "add paint to the garage list"})
		if !r.Review || r.ListID != inbox || r.ListName != "Inbox" || !strings.Contains(r.Message, "“Inbox · To review”") {
			t.Fatalf("%+v", r)
		}
		if got := sam.categoryOf(r.ReviewTaskID); got != "To review" {
			t.Fatalf("note %d is in category %q", i, got)
		}
	}
	if n := sam.categoryCount(inbox, "To review"); n != 1 {
		t.Fatalf("%d To review categories, want 1", n)
	}
	if _, ok := sam.listNamed(tok, "Needs review"); ok {
		t.Fatal("a Needs review list was made")
	}
}

func TestTheInboxsOwnToReviewCategoryIsReused(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	inbox := sam.newList("Inbox")
	cat := newID()
	sam.push(sam.change("category", cat, "list_id", inbox, "name", "to REVIEW", "color", "rose", "position", "V"))
	_, r := e.say(tok, map[string]any{"text": "add paint to the garage list"})
	if got := sam.categoryOf(r.ReviewTaskID); got != "to REVIEW" || sam.categoryCount(inbox, "To review")+sam.categoryCount(inbox, "to REVIEW") != 1 {
		t.Fatalf("category %q, want the existing one reused", got)
	}
}

func TestANeedsReviewListThePersonStillHasKeepsBeingUsed(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	sam.newList("Inbox")
	review := sam.newList("Needs review")
	_, r := e.say(tok, map[string]any{"text": "add paint to the garage list"})
	if r.ListID != review || sam.categoryOf(r.ReviewTaskID) != "" {
		t.Fatalf("%+v category %q: the note belongs in the list they still have", r, sam.categoryOf(r.ReviewTaskID))
	}
}

func TestACallerThatNamesAReviewListGetsIt(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	sam.newList("Inbox")
	_, r := e.say(tok, map[string]any{"text": "add paint to the garage list", "reviewList": "Check these"})
	if r.ListName != "Check these" || sam.categoryOf(r.ReviewTaskID) != "" {
		t.Fatalf("%+v", r)
	}
}

func TestAnotherPersonsInboxIsNeverWhereMyNotesGo(t *testing.T) {
	e := newEnv(t)
	sam, kim := e.signIn("sam"), e.signIn("kim")
	theirs := kim.newList("Inbox")
	if r := kim.share(theirs, sam, "editor"); r.code != 204 && r.code != 200 {
		t.Fatalf("share: %d %s", r.code, r.body)
	}
	tok := sam.mintToken("Watch")
	_, r := e.say(tok, map[string]any{"text": "add paint to the garage list"})
	if r.ListID == theirs {
		t.Fatal("the note went into Kim's Inbox, which Sam can edit but does not own")
	}
	if r.ListName != "Inbox" {
		t.Fatalf("%+v: expected Sam's own new Inbox", r)
	}
}

func TestAnInboxAtTheCategoryLimitStillTakesTheNote(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	inbox := sam.newList("Inbox")
	for i := 0; i < 30; i++ {
		sam.push(sam.change("category", newID(), "list_id", inbox, "name", "c"+strconv.Itoa(i), "color", "teal", "position", "V"+string(rune('a'+i/26))+string(rune('a'+i%26))))
	}
	code, r := e.say(tok, map[string]any{"text": "add paint to the garage list"})
	if code != 201 || r.ListID != inbox || sam.categoryOf(r.ReviewTaskID) != "" {
		t.Fatalf("%d %+v: the note should still be saved, with no category", code, r)
	}
}

// A first-ever doubtful add needs the Inbox twice (where the items go, and where the note goes). It must be one list.
func TestAFirstDoubtfulAddMakesOneInboxHoldingBothTheItemsAndTheNote(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	code, r := e.say(tok, map[string]any{"text": "add call mom at 6", "tz": "America/New_York"})
	if code != 201 || !r.Review {
		t.Fatalf("%d %+v", code, r)
	}
	inboxes := 0
	for _, en := range sam.pull(nil).Entities {
		if en.Type == "list" {
			var n string
			_ = jsonUnmarshal(en.Fields["name"].Value, &n)
			if n == "Inbox" {
				inboxes++
			}
		}
	}
	if inboxes != 1 {
		t.Fatalf("%d lists named Inbox, want 1", inboxes)
	}
	rows := sam.tasksOf(r.ListID)
	titles := ordered(rows, "")
	if len(titles) != 2 || sam.categoryOf(r.ReviewTaskID) != "To review" {
		t.Fatalf("Inbox holds %v; the note is in %q", titles, sam.categoryOf(r.ReviewTaskID))
	}
}

// "add X to look at later": a destination that is a category of the Inbox files the items there.
func TestSayingACategoryNameFilesTheItemsInTheInboxUnderIt(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	inbox := sam.newList("Inbox")
	sam.push(sam.change("category", newID(), "list_id", inbox, "name", "Look at later", "color", "blue", "position", "V"))
	_, r := e.say(tok, map[string]any{"text": "add the bike plan to look at later"})
	if r.Review || r.ListID != inbox || len(r.Tasks) != 1 || r.Unfound != "" {
		t.Fatalf("%+v", r)
	}
	if got := sam.categoryOf(r.Tasks[0].ID); got != "Look at later" {
		t.Fatalf("category %q", got)
	}
	if !strings.Contains(r.Message, "Inbox · Look at later") {
		t.Fatalf("message %q", r.Message)
	}
}

// A list of that name wins over a category; an unknown category still goes to review; a near miss is flagged.
func TestSpokenCategoriesNeverBeatListsOrGuess(t *testing.T) {
	e := newEnv(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	inbox := sam.newList("Inbox")
	groceries := sam.newList("Groceries")
	sam.push(sam.change("category", newID(), "list_id", inbox, "name", "Groceries", "color", "blue", "position", "V"))
	sam.push(sam.change("category", newID(), "list_id", inbox, "name", "Look at later", "color", "blue", "position", "W"))
	_, r := e.say(tok, map[string]any{"text": "add milk to groceries"})
	if r.ListID != groceries || sam.categoryOf(r.Tasks[0].ID) != "" {
		t.Fatalf("a list should win: %+v", r)
	}
	_, r = e.say(tok, map[string]any{"text": "add a thing to read someday"})
	if !r.Review || r.Unfound == "" {
		t.Fatalf("an unknown place must go to review: %+v", r)
	}
	_, r = e.say(tok, map[string]any{"text": "add a thing to look at lator"})
	if !r.Review || r.ListID != inbox || sam.categoryOf(r.Tasks[0].ID) != "Look at later" {
		t.Fatalf("a near miss is used but flagged: %+v", r)
	}
}

// The newer ways of saying when ("next month", "tomorrow morning", "every other tuesday", "remind me to…") are read
// by the same server code whether typed in the add box or dictated, and what the server decides is what the person
// is told and what is saved.
func TestTheNewWaysOfSayingWhenAreUnderstoodWhenSpoken(t *testing.T) {
	e := newEnv(t)
	fixedNow(t)
	sam := e.signIn("sam")
	tok := sam.mintToken("Watch")
	say := func(text string) (int, struct {
		Review   bool
		Due      string
		Repeat   string
		RemindAt string
		Title    string
		ID       string
		Message  string
	}) {
		code, r := e.say(tok, map[string]any{"text": text, "tz": "America/New_York"})
		var out struct {
			Review   bool
			Due      string
			Repeat   string
			RemindAt string
			Title    string
			ID       string
			Message  string
		}
		out.Review, out.Due, out.Repeat, out.RemindAt, out.Message = r.Review, r.Due, r.Repeat, r.RemindAt, r.Message
		if len(r.Tasks) > 0 {
			out.Title, out.ID = r.Tasks[0].Title, r.Tasks[0].ID
		}
		return code, out
	}

	for _, c := range []struct {
		said, title, due, remind string
		review                   bool // a guess was made, so a note to check it is added
	}{
		{"Add pay rent next month", "pay rent", "2026-12-01", "", true}, // "next month" could mean the 1st or a month from now
		{"Add call the school next week", "call the school", "2026-11-23", "", true},
		{"Add barbecue this weekend", "barbecue", "2026-11-21", "", false},
		{"Add gym tomorrow morning", "gym", "2026-11-19", "2026-11-19T14:00:00Z", true},       // 9 AM New York, chosen for "morning"
		{"Add gym tomorrow evening at 7", "gym", "2026-11-19", "2026-11-20T00:00:00Z", false}, // 7 PM, settled by "evening"
		{"Add dentist on dec 3 2027", "dentist", "2027-12-03", "", false},
		{"Add dentist on 3 dec", "dentist", "2026-12-03", "", false},
		{"Add pay rent on the 1st", "pay rent", "2026-12-01", "", false},
		{"Remind me to call mom friday", "Call mom", "2026-11-20", "2026-11-20T14:00:00Z", true}, // 9 AM, none was said
		{"Remind me to call mom friday at 5pm", "Call mom", "2026-11-20", "2026-11-20T22:00:00Z", false},
		{"Add plan the trip in 2 months", "plan the trip", "2027-01-18", "2027-01-18T20:00:00Z", false},
	} {
		code, r := say(c.said)
		if code != 201 || r.Title != c.title || r.Due != c.due || r.RemindAt != c.remind || r.Review != c.review {
			t.Errorf("%q -> %d %+v", c.said, code, r)
		}
	}

	// A repeat on every other Tuesday is saved as one, every two weeks.
	code, r := say("Add take out the trash every other tuesday")
	if code != 201 || r.Title != "take out the trash" || r.Repeat != "weekly" || r.Due != "2026-11-24" {
		t.Fatalf("%d %+v", code, r)
	}
	for _, en := range sam.pull(nil).Entities {
		if en.ID == r.ID && (string(en.Fields["repeat_every"].Value) != "2" || string(en.Fields["repeat_days"].Value) != "[2]") {
			t.Fatalf("fields %+v", en.Fields)
		}
	}

	// A guess is reported, with the time it chose.
	if _, r := say("Add gym tomorrow morning"); !strings.Contains(r.Message, "Due Thu Nov 19, reminder at 9:00 AM") {
		t.Errorf("the message: %q", r.Message)
	}

	// A quantity or the nth weekday of a month is not a date: the whole sentence is the task, with no date.
	for _, said := range []string{"Add buy 2 may flowers", "Add book club first monday of the month"} {
		code, r := say(said)
		if code != 201 || r.Due != "" || r.RemindAt != "" || !strings.EqualFold(r.Title, strings.TrimPrefix(said, "Add ")) {
			t.Errorf("%q -> %d %+v", said, code, r)
		}
	}
}
