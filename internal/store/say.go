package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/voice"
	"todone-web-api/internal/when"
)

// SayReq is one sentence: "Add milk, eggs and bread to shoprite groceries".
type SayReq struct {
	Text string `json:"text"`
	// ID makes a retry safe: the same id sent again adds nothing (see CaptureReq.ID). Each item's task
	// id is derived from it, so a sentence with several items is added once or not at all.
	ID string `json:"id"`
	// DefaultList is where items go when the sentence names no destination (made if missing). Default "Inbox".
	DefaultList string `json:"defaultList"`
	// ReviewList is where anything uncertain is sent for a second look (made if missing). Default: the person's Inbox,
	// under its "To review" category (a "Needs review" list they still have is used instead).
	ReviewList string `json:"reviewList"`
	// TZ is the device's time zone (IANA name, e.g. "America/New_York"): "tomorrow at 9am" means 9am there.
	// If missing, the person's saved zone is used, then the server's.
	TZ string `json:"tz"`
}

// reviewCategoryName and reviewCategoryColor are the Inbox category a doubtful add's note is filed under.
const (
	reviewCategoryName  = "To review"
	reviewCategoryColor = "amber"
)

// ReviewDelay is how long after saying something the reminder to check a doubtful add comes.
const ReviewDelay = 5 * time.Minute

type SayTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type SayRes struct {
	Message     string    `json:"message"` // ready to show a person
	ListID      string    `json:"listId"`
	ListName    string    `json:"listName"`
	ParentID    string    `json:"parentId,omitempty"` // set when the items went under a task, as subtasks
	ParentTitle string    `json:"parentTitle,omitempty"`
	Tasks       []SayTask `json:"tasks"`
	Duplicate   bool      `json:"duplicate"`
	Unfound     string    `json:"unfound,omitempty"` // a destination that was named but matched nothing (or was ambiguous)
	// Review: this add was not certain, so a "Review: ..." task with a note and a reminder was made.
	Review       bool   `json:"review"`
	ReviewTaskID string `json:"reviewTaskId,omitempty"`
	Due          string `json:"due,omitempty"`      // "YYYY-MM-DD", set on every item when a date was said
	Repeat       string `json:"repeat,omitempty"`   // daily, weekly, monthly or yearly, when a repeat was said
	RemindAt     string `json:"remindAt,omitempty"` // RFC 3339, when a time was said
}

var sayNamespace = uuid.MustParse("6f6f6d0e-70d0-4c0a-9a6e-5a1a2b3c4d5e") // for ids derived from a sentence's id

// openTopLevelTasks are the open tasks that items could be added under, in the given lists.
func (s *Store) openTopLevelTasks(ctx context.Context, listIDs []string) ([]voice.Task, error) {
	if len(listIDs) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text, list_id::text, COALESCE(fields->'title'->>'value','') FROM entities
WHERE type='task' AND list_id = ANY($1::uuid[]) AND (fields->'parent_id'->>'value') IS NULL
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE((fields->'completed'->>'value')::boolean, false) = false`, pq.Array(listIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []voice.Task
	for rows.Next() {
		var t voice.Task
		if err := rows.Scan(&t.ID, &t.ListID, &t.Title); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// knownTitles are the names of tasks and subtasks the person already has in the given lists, which is how
// a sentence with no commas ("paper towel toilet paper") can still be split into the items they use.
func (s *Store) knownTitles(ctx context.Context, listIDs []string) ([]string, error) {
	if len(listIDs) == 0 {
		return nil, nil
	}
	titles, err := queryStrings(ctx, s.db, `
SELECT DISTINCT COALESCE(fields->'title'->>'value','') FROM entities
WHERE type='task' AND list_id = ANY($1::uuid[])
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false
LIMIT 5000`, pq.Array(listIDs))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(titles, func(t string) bool { return t == "" }), nil
}

// edgePosition is the smallest position among the live tasks under a parent (or at the top of a list), or the largest
// with last.
func (s *Store) edgePosition(ctx context.Context, listID, parentID string, last bool) (string, error) {
	q := `SELECT COALESCE(fields->'position'->>'value','') FROM entities
WHERE type='task' AND list_id=$1 AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false AND `
	args := []any{listID}
	if parentID == "" {
		q += `(fields->'parent_id'->>'value') IS NULL`
	} else {
		q += `fields->'parent_id'->>'value' = $2`
		args = append(args, parentID)
	}
	positions, err := queryStrings(ctx, s.db, q, args...)
	if err != nil {
		return "", err
	}
	edge := ""
	for _, p := range positions {
		if p != "" && (edge == "" || (p > edge) == last) { // plain string order, as the clients use
			edge = p
		}
	}
	return edge, nil
}

// firstPosition is where the top of the tasks under a parent is.
func (s *Store) firstPosition(ctx context.Context, listID, parentID string) (string, error) {
	return s.edgePosition(ctx, listID, parentID, false)
}

// addsAtBottom reports whether this person has set what they add to this list to go at the end (their own setting,
// changed with the button in the app's add box).
func (s *Store) addsAtBottom(ctx context.Context, userID, listID string) (bool, error) {
	var bottom bool
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((fields->'add_bottom'->>'value')::boolean, false) FROM entities
WHERE type='listpref' AND id=$1`, merge.ListPrefID(userID, listID)).Scan(&bottom)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return bottom, err
}

// CaptureSay adds what a sentence asks for: items to a list, or as subtasks of a task, at the top, in
// the order said. It goes through the ordinary sync path as the person.
func (s *Store) CaptureSay(ctx context.Context, userID string, r SayReq) (SayRes, error) {
	if Limited(ctx) {
		return SayRes{}, ErrForbidden // a sentence can make lists and pick any of them: not for a key limited to some
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrBadRequest}, a...)...)
	}
	text := strings.TrimSpace(r.Text)
	if text == "" {
		return SayRes{}, bad("there was nothing to add")
	}
	if utf8.RuneCountInString(text) > 2000 || strings.ContainsRune(text, 0) {
		return SayRes{}, bad("that is too long, or has a character that cannot be kept")
	}
	if r.ID != "" && !merge.ValidID(r.ID) {
		return SayRes{}, bad("id must be a lower-case UUID")
	}

	targets, err := s.CaptureTargets(ctx, userID)
	if err != nil {
		return SayRes{}, err
	}
	var lists []voice.List
	var ids []string
	names := map[string]string{}
	for _, t := range targets {
		lists = append(lists, voice.List{ID: t.ID, Name: t.Name})
		ids = append(ids, t.ID)
		names[t.ID] = t.Name
	}
	tasks, err := s.openTopLevelTasks(ctx, ids)
	if err != nil {
		return SayRes{}, err
	}
	titles := map[string]string{}
	for _, t := range tasks {
		titles[t.ID] = t.Title
	}

	// A spoken date and time ("on friday at 9am", "tonight at 6pm") come out first, so they are not taken for
	// part of a list name or an item. Names that look like dates ("Monday plans") are left alone.
	loc := s.zoneFor(ctx, userID, r.TZ)
	var protect []string
	for _, l := range lists {
		protect = append(protect, l.Name)
	}
	for _, t := range tasks {
		protect = append(protect, t.Title)
	}
	spoken := when.Extract(text, s.spokenNow(), loc, protect)
	if strings.TrimSpace(spoken.Text) == "" {
		return SayRes{}, bad("there was nothing to add")
	}
	text = spoken.Text

	known, err := s.knownTitles(ctx, ids) // names already in use, for splitting what was said without commas
	if err != nil {
		return SayRes{}, err
	}
	plan := voice.RouteWith(text, lists, tasks, known)
	if len(plan.Items) == 0 {
		return SayRes{}, bad("there was nothing to add")
	}
	n := len(plan.Items)

	// Where it goes, and whether anything about it is a guess. The rule: an exact match is placed quietly;
	// anything else is flagged for review, and what cannot be placed goes to the review list, not to a
	// real list it might not belong in.
	doubts := append([]string{}, spoken.Doubts...) // things about the date or time that were interpreted
	toReview := false                              // the items themselves go under the review task
	var res SayRes
	newList := ""
	// "add X to look at later": a destination that is not a list or task may name a category of the default list
	// (the Inbox). The items go there, filed under it.
	spokenCat, spokenCatName := "", ""
	if plan.Target == nil && plan.Unfound != "" && !plan.Ambiguous {
		defName := strings.TrimSpace(r.DefaultList)
		if defName == "" {
			defName = "Inbox"
		}
		for _, t := range targets {
			if !strings.EqualFold(t.Name, defName) {
				continue
			}
			cn := make([]string, len(t.Categories))
			for i, c := range t.Categories {
				cn[i] = c.Name
			}
			if i, fuzzy, ok := voice.MatchName(plan.Dest, cn); ok {
				plan.Target, plan.Unfound, plan.Fuzzy = &voice.Target{ListID: t.ID}, "", fuzzy
				spokenCat, spokenCatName = t.Categories[i].ID, t.Categories[i].Name
			}
			break
		}
	}
	where := func() string { // where the items went, for notes and messages
		if spokenCatName != "" {
			return res.ListName + " · " + spokenCatName
		}
		if res.ParentTitle != "" {
			return res.ListName + " › " + res.ParentTitle
		}
		return res.ListName
	}
	switch {
	case plan.Target != nil:
		res.ListID, res.ListName = plan.Target.ListID, names[plan.Target.ListID]
		res.ParentID, res.ParentTitle = plan.Target.TaskID, titles[plan.Target.TaskID]
		if plan.Fuzzy {
			doubts = append(doubts, fmt.Sprintf("“%s” was not an exact match for anything of yours. I used %s.", plan.Dest, where()))
		}
	case plan.Unfound != "":
		toReview = true
		res.Unfound = plan.Unfound
		if plan.Ambiguous {
			doubts = append(doubts, fmt.Sprintf("More than one of your lists or tasks fits “%s”, so I did not guess.", plan.Unfound))
		} else {
			doubts = append(doubts, fmt.Sprintf("I could not match “%s” to one of your lists or tasks.", plan.Unfound))
		}
	default:
		def := strings.TrimSpace(r.DefaultList)
		if def == "" {
			def = "Inbox"
		}
		if utf8.RuneCountInString(def) > 200 || strings.ContainsRune(def, 0) {
			return SayRes{}, bad("a list name is up to 200 characters")
		}
		for _, t := range targets {
			if strings.EqualFold(t.Name, def) {
				res.ListID, res.ListName = t.ID, t.Name
			}
		}
		if res.ListID == "" {
			newList, res.ListName = def, def
		}
	}
	if plan.Unsure != "" {
		doubts = append(doubts, plan.Unsure)
	}
	review := len(doubts) > 0

	// The review list, if needed. A caller that names one gets it (made if missing). Otherwise, as nobody keeps a separate
	// "Needs review" list any more, the note goes in the person's own Inbox under its "To review" category (both made if
	// missing); a "Needs review" list they still have (one shared with someone, say) keeps being used.
	reviewName, reviewListID, newReviewList := "", "", false
	reviewCat, newReviewCat, reviewCatPos := "", false, ""
	reviewLabel := ""
	if review {
		reviewName = strings.TrimSpace(r.ReviewList)
		inboxReview := false
		if reviewName == "" {
			reviewName = "Needs review"
			inboxReview = true
			for _, t := range targets {
				if strings.EqualFold(t.Name, reviewName) {
					inboxReview = false // still in use: keep using it
				}
			}
			if inboxReview {
				reviewName = "Inbox"
			}
		}
		if utf8.RuneCountInString(reviewName) > 200 || strings.ContainsRune(reviewName, 0) {
			return SayRes{}, bad("a list name is up to 200 characters")
		}
		var reviewTarget *CaptureTarget
		for i, t := range targets {
			if strings.EqualFold(t.Name, reviewName) && (!inboxReview || t.Role == "owner") { // someone else's Inbox is not where my notes go
				reviewListID, reviewName, reviewTarget = t.ID, t.Name, &targets[i]
				break
			}
		}
		if reviewListID == "" {
			reviewListID, newReviewList = uuid.NewString(), true
		}
		reviewLabel = reviewName
		if inboxReview {
			reviewLabel = reviewName + " · " + reviewCategoryName
			last := ""
			if reviewTarget != nil {
				for _, c := range reviewTarget.Categories {
					if strings.EqualFold(c.Name, reviewCategoryName) && reviewCat == "" {
						reviewCat = c.ID
					}
					last = max(last, c.Position)
				}
				if reviewCat == "" && len(reviewTarget.Categories) >= merge.MaxCategories {
					reviewLabel = reviewName // no room for another category: the note goes in the Inbox without one
				}
			}
			if reviewCat == "" && reviewLabel != reviewName {
				reviewCat, newReviewCat, reviewCatPos = uuid.NewString(), true, last
			}
		}
	}

	// The ids, derived from the sentence's id so a retry maps onto the same tasks.
	derive := func(label string) string {
		if r.ID == "" {
			return uuid.NewString()
		}
		return uuid.NewSHA1(sayNamespace, []byte(r.ID+"#"+label)).String()
	}
	taskIDs := make([]string, n)
	for i := range taskIDs {
		taskIDs[i] = derive(fmt.Sprint(i))
	}
	reviewTaskID := ""
	if review {
		reviewTaskID = derive("review")
	}
	if r.ID != "" {
		var existingList string
		err := s.db.QueryRowContext(ctx, `SELECT list_id::text FROM entities WHERE type='task' AND id=$1`, taskIDs[0]).Scan(&existingList)
		if err == nil {
			if _, rerr := listRole(ctx, s.db, existingList, userID); rerr != nil {
				return SayRes{}, bad("that id is already in use")
			}
			res.ListID, res.ListName, res.Duplicate = existingList, s.listName(ctx, existingList), true
			for i, it := range plan.Items {
				res.Tasks = append(res.Tasks, SayTask{taskIDs[i], it})
			}
			res.Review, res.ReviewTaskID = review, reviewTaskID
			res.Message = "Those were already added to " + res.ListName + "."
			return res, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SayRes{}, err
		}
	}

	if toReview { // the items go under the review task, in the review list
		res.ListID, res.ListName = reviewListID, reviewName
		res.ParentID, res.ParentTitle = reviewTaskID, ""
		newList = ""
	} else if newList != "" {
		res.ListID = uuid.NewString()
	}
	// A first-ever doubtful add can need the Inbox twice (where the items go, and where the note goes): one list, made once.
	reviewListMadeBelow := false
	if review && newReviewList && newList != "" && strings.EqualFold(newList, reviewName) {
		reviewListID, reviewListMadeBelow = res.ListID, true
	}

	// Which end of the list the items go to. What cannot be placed, and the note asking for a look, stay on top
	// where they are noticed.
	bottom := false
	if !toReview && newList == "" {
		var err error
		if bottom, err = s.addsAtBottom(ctx, userID, res.ListID); err != nil {
			return SayRes{}, err
		}
	}
	placed := func() string { // where(), saying so when it is not the top, as it is then out of sight in a long list
		if bottom {
			return "the bottom of " + where()
		}
		return where()
	}

	var changes []merge.Change
	text200 := truncate(text, 300)

	// 1. The review task first, so a failure later never leaves a guess with no flag.
	if review {
		if newReviewList && !reviewListMadeBelow {
			changes = append(changes, merge.Change{Type: merge.TypeList, ID: reviewListID, Fields: map[string]merge.FieldState{
				"name": s.serverField(jsonString(reviewName)),
			}})
		}
		if newReviewCat {
			pos, err := fracindex.Between(reviewCatPos, "")
			if err != nil {
				return SayRes{}, err
			}
			changes = append(changes, merge.Change{Type: merge.TypeCategory, ID: reviewCat, Fields: map[string]merge.FieldState{
				"list_id":  s.serverField(jsonString(reviewListID)),
				"name":     s.serverField(jsonString(reviewCategoryName)),
				"color":    s.serverField(jsonString(reviewCategoryColor)),
				"position": s.serverField(jsonString(pos)),
			}})
		}
		first := ""
		if !newReviewList {
			var err error
			if first, err = s.firstPosition(ctx, reviewListID, ""); err != nil {
				return SayRes{}, err
			}
		}
		pos, err := fracindex.Between("", first)
		if err != nil {
			return SayRes{}, err
		}
		var what string
		if toReview {
			what = "I put the items under this task, because I could not tell where they belong. Move them where they should go, then complete this task."
		} else {
			what = fmt.Sprintf("I added the items to %s. If that is wrong, move them, then complete this task.", placed())
		}
		note := fmt.Sprintf("Heard: “%s”\nUnderstood as: %s\n", text200, strings.Join(plan.Items, "; "))
		for _, d := range doubts {
			note += "Problem: " + d + "\n"
		}
		note += "What I did: " + what
		reviewFields := map[string]merge.FieldState{
			"list_id":     s.serverField(jsonString(reviewListID)),
			"parent_id":   s.serverField(json.RawMessage("null")),
			"title":       s.serverField(jsonString("Review: " + truncate(text, 100))),
			"description": s.serverField(jsonString(truncate(note, 10000))),
			"position":    s.serverField(jsonString(pos)),
		}
		if reviewCat != "" {
			reviewFields["category_id"] = s.serverField(jsonString(reviewCat))
		}
		changes = append(changes,
			merge.Change{Type: merge.TypeTask, ID: reviewTaskID, Fields: reviewFields},
			// The person's own reminder (personal: nobody else sees it), the same id the apps use.
			merge.Change{Type: merge.TypeReminder, ID: merge.ReminderID(userID, reviewTaskID), Fields: map[string]merge.FieldState{
				"task_id":   s.serverField(jsonString(reviewTaskID)),
				"remind_at": s.serverField(jsonString(s.now().Add(ReviewDelay).UTC().Format(time.RFC3339))),
			}},
		)
	}

	// 2. The items, in the order said, above whatever is already there (or below it, if this person adds at the end).
	edge := ""
	if newList == "" && !(toReview) {
		var err error
		if edge, err = s.edgePosition(ctx, res.ListID, res.ParentID, bottom); err != nil {
			return SayRes{}, err
		}
	}
	keys := make([]string, n)
	for i := range keys {
		at, a, b := n-1-i, "", edge // from the last item up, each above the one before
		if bottom {
			at, a, b = i, edge, "" // from the first item down, each below the one before
		}
		k, err := fracindex.Between(a, b)
		if err != nil {
			return SayRes{}, err
		}
		keys[at], edge = k, k
	}
	if newList != "" {
		changes = append(changes, merge.Change{Type: merge.TypeList, ID: res.ListID, Fields: map[string]merge.FieldState{
			"name": s.serverField(jsonString(newList)),
		}})
	}
	parent := json.RawMessage("null")
	if res.ParentID != "" {
		parent = jsonString(res.ParentID)
	}
	for i, it := range plan.Items {
		it = truncate(it, 500)
		res.Tasks = append(res.Tasks, SayTask{taskIDs[i], it})
		fields := map[string]merge.FieldState{
			"list_id":   s.serverField(jsonString(res.ListID)),
			"parent_id": s.serverField(parent),
			"title":     s.serverField(jsonString(it)),
			"position":  s.serverField(jsonString(keys[i])),
		}
		if spokenCat != "" {
			fields["category_id"] = s.serverField(jsonString(spokenCat))
		}
		if spoken.Due != "" {
			fields["due_date"] = s.serverField(jsonString(spoken.Due))
		}
		if spoken.Repeat != "" { // "every tuesday": the task repeats when it is ticked
			fields["repeat"] = s.serverField(jsonString(spoken.Repeat))
			fields["repeat_every"] = s.serverField(json.RawMessage(strconv.Itoa(spoken.Every)))
			if len(spoken.Days) > 0 {
				days, _ := json.Marshal(spoken.Days)
				fields["repeat_days"] = s.serverField(days)
			}
		}
		changes = append(changes, merge.Change{Type: merge.TypeTask, ID: taskIDs[i], Fields: fields})
		if spoken.Remind != nil { // the person's own reminder on each item (personal; nobody else sees it)
			changes = append(changes, merge.Change{Type: merge.TypeReminder, ID: merge.ReminderID(userID, taskIDs[i]), Fields: map[string]merge.FieldState{
				"task_id":   s.serverField(jsonString(taskIDs[i])),
				"remind_at": s.serverField(jsonString(spoken.Remind.UTC().Format(time.RFC3339))),
				"tz":        s.serverField(jsonString(loc.String())),
				"tz_mode":   s.serverField(jsonString("fixed")),
			}})
		}
	}
	res.Due, res.Repeat = spoken.Due, spoken.Repeat
	if spoken.Remind != nil {
		res.RemindAt = spoken.Remind.UTC().Format(time.RFC3339)
	}
	if err := s.serverWrite(ctx, userID, changes); err != nil {
		return SayRes{}, err
	}

	what := fmt.Sprintf("%d items", n)
	switch {
	case n == 1:
		what = "“" + res.Tasks[0].Title + "”"
	case n <= 6: // show them, so a wrong split is plain to see
		var ts []string
		for _, t := range res.Tasks {
			ts = append(ts, t.Title)
		}
		what = fmt.Sprintf("%d items (%s)", n, strings.Join(ts, "; "))
	}
	res.Review, res.ReviewTaskID = review, reviewTaskID
	switch {
	case toReview:
		res.Message = fmt.Sprintf("I couldn't place %s (%s), so I put %s in “%s” and will remind you in 5 minutes to review it.", what, strings.TrimSuffix(doubts[0], "."), what, reviewLabel)
		if plan.Ambiguous {
			res.Message = fmt.Sprintf("More than one list or task fits “%s”, so I put %s in “%s” and will remind you in 5 minutes to review it.", plan.Unfound, what, reviewLabel)
		} else {
			res.Message = fmt.Sprintf("I couldn't match “%s” to one of your lists or tasks, so I put %s in “%s” and will remind you in 5 minutes to review it.", plan.Unfound, what, reviewLabel)
		}
	case review:
		res.Message = fmt.Sprintf("Added %s to %s. I wasn't completely sure, so I added a note in “%s” and will remind you in 5 minutes to check it.", what, placed(), reviewLabel)
	default:
		res.Message = fmt.Sprintf("Added %s to %s.", what, placed())
	}
	res.Message += whenSummary(spoken, loc)
	return res, nil
}

// whenSummary spells out what date and time were understood, so a misheard one is easy to see.
func whenSummary(w when.Result, loc *time.Location) string {
	if w.Due == "" {
		return ""
	}
	due, _ := time.ParseInLocation("2006-01-02", w.Due, loc)
	out := " Due " + due.Format("Mon Jan 2")
	if w.Remind != nil {
		r := w.Remind.In(loc)
		if r.Format("2006-01-02") == w.Due {
			out += ", reminder at " + r.Format("3:04 PM")
		} else {
			out += ", reminder " + r.Format("Mon Jan 2 at 3:04 PM")
		}
	}
	return out + "."
}

// zoneFor is the time zone to read "tomorrow at 9am" in: the device's, else the person's saved one, else the server's.
func (s *Store) zoneFor(ctx context.Context, userID, requested string) *time.Location {
	if requested != "" && len(requested) <= 64 {
		if l, err := time.LoadLocation(requested); err == nil {
			return l
		}
	}
	if st, err := s.Settings(ctx, userID); err == nil && st.TZ != "" {
		if l, err := time.LoadLocation(st.TZ); err == nil {
			return l
		}
	}
	return time.Local
}

// spokenNow is "now" for reading spoken dates ("tomorrow", "friday"). It is the clock unless a test pins it.
func (s *Store) spokenNow() time.Time {
	if s.speechClock != nil {
		return s.speechClock()
	}
	return s.now()
}

// SetSpokenClock pins the time that "tomorrow" and "friday" are read against (tests); nil restores the clock.
func (s *Store) SetSpokenClock(f func() time.Time) { s.speechClock = f }
