package store

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/merge"
)

// fracBetween is a position between two neighbours; "" for either means the end of the list on that side.
func fracBetween(a, b string) (string, error) { return fracindex.Between(a, b) }

// The public API's view of the data (see internal/api/v1data.go). Reads decode the same stored fields the sync reads,
// and writes are the same changes the apps send (stamped by the server's clock) through the same Push, so every rule,
// permission, history entry and notice applies exactly as it does for the apps.

// ErrPrecondition is an If-Match that no longer matches: the task changed since the caller read it.
var ErrPrecondition = errors.New("the task has changed since you read it")

// RList is a list as the public API shows it.
type RList struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	Icon    string `json:"icon"`
	Role    string `json:"role"` // the caller's: owner, editor, helper or viewer
	Owner   Member `json:"owner"`
	Shared  bool   `json:"shared"`
	Deleted bool   `json:"deleted,omitempty"`
	trashed bool   // deleted by a person, so in the Trash (see APITrash)
}

// RTask is a task or subtask (parentId set) as the public API shows it.
type RTask struct {
	ID          string  `json:"id"`
	ListID      string  `json:"listId"`
	ParentID    *string `json:"parentId"`
	Title       string  `json:"title"`
	Notes       string  `json:"notes"`
	Completed   bool    `json:"completed"`
	Important   bool    `json:"important"`
	CategoryID  *string `json:"categoryId"`
	URL         *string `json:"url"`
	Due         *string `json:"due"`
	Assignee    *string `json:"assignee"`
	Repeat      string  `json:"repeat"`
	RepeatEvery int     `json:"repeatEvery"`
	RepeatDays  []int   `json:"repeatDays"`
	RepeatUntil *string `json:"repeatUntil"`
	LastDone    *string `json:"lastDone"`
	Position    string  `json:"position"`
	ETag        string  `json:"etag"`
	Deleted     bool    `json:"deleted,omitempty"`
	fields      map[string]merge.FieldState
}

// RCategory is one of a list's categories.
type RCategory struct {
	ID       string `json:"id"`
	ListID   string `json:"listId"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Position string `json:"position"`
}

// RReminder is one of the caller's own reminders on a task.
type RReminder struct {
	ID         string  `json:"id"`
	TaskID     string  `json:"taskId"`
	RemindAt   *string `json:"remindAt"`
	Repeat     string  `json:"repeat"`
	RepeatDays []int   `json:"repeatDays"`
	TZ         string  `json:"tz"`
	TZMode     string  `json:"tzMode"`
	Wall       string  `json:"wall"`
	OnDue      string  `json:"onDue"`
}

func fieldAs(f map[string]merge.FieldState, name string, dst any) {
	if v, ok := f[name]; ok && len(v.Value) > 0 {
		_ = json.Unmarshal(v.Value, dst)
	}
}

func decodeFields(raw []byte) (map[string]merge.FieldState, error) {
	f := map[string]merge.FieldState{}
	return f, json.Unmarshal(raw, &f)
}

func taskFrom(id, listID string, f map[string]merge.FieldState) RTask {
	t := RTask{ID: id, ListID: listID, RepeatDays: []int{}, fields: f}
	var deleted bool
	fieldAs(f, "parent_id", &t.ParentID)
	fieldAs(f, "title", &t.Title)
	fieldAs(f, "description", &t.Notes)
	fieldAs(f, "completed", &t.Completed)
	fieldAs(f, "important", &t.Important)
	fieldAs(f, "category_id", &t.CategoryID)
	fieldAs(f, "url", &t.URL)
	fieldAs(f, "due_date", &t.Due)
	fieldAs(f, "assignee", &t.Assignee)
	fieldAs(f, "repeat", &t.Repeat)
	fieldAs(f, "repeat_every", &t.RepeatEvery)
	fieldAs(f, "repeat_days", &t.RepeatDays)
	if t.RepeatDays == nil {
		t.RepeatDays = []int{}
	}
	fieldAs(f, "repeat_until", &t.RepeatUntil)
	fieldAs(f, "last_done", &t.LastDone)
	fieldAs(f, "position", &t.Position)
	fieldAs(f, "deleted", &deleted)
	t.Deleted = deleted
	t.ETag = etagOf(f)
	return t
}

// etagOf names the state of a task: it changes whenever any field does.
func etagOf(f map[string]merge.FieldState) string {
	names := make([]string, 0, len(f))
	for n := range f {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha1.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s=%s;", n, f[n].Stamp)
	}
	return `"` + hex.EncodeToString(h.Sum(nil))[:16] + `"`
}

// APILists is every list the person can see (and, for a key limited to some lists, may reach), not deleted.
func (s *Store) APILists(ctx context.Context, userID string) ([]RList, error) {
	return s.apiLists(ctx, userID, false)
}

// apiLists is APILists, or with the deleted ones too.
func (s *Store) apiLists(ctx context.Context, userID string, withDeleted bool) ([]RList, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT l.id, l.owner_id, ou.username, ou.display_name,
       CASE WHEN l.owner_id = $1 THEN 'owner' ELSE m.role END,
       (SELECT count(*) FROM list_members x WHERE x.list_id = l.id), e.fields
FROM lists l
JOIN users ou ON ou.id = l.owner_id
JOIN entities e ON e.type='list' AND e.id = l.id
LEFT JOIN list_members m ON m.list_id = l.id AND m.user_id = $1
WHERE l.owner_id = $1 OR m.user_id = $1
ORDER BY l.created_at, l.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RList{}
	for rows.Next() {
		var l RList
		var members int
		var raw []byte
		if err := rows.Scan(&l.ID, &l.Owner.UserID, &l.Owner.Username, &l.Owner.DisplayName, &l.Role, &members, &raw); err != nil {
			return nil, err
		}
		f, err := decodeFields(raw)
		if err != nil {
			return nil, err
		}
		l.Owner.Role = "owner"
		l.Shared = members > 0
		fieldAs(f, "name", &l.Name)
		fieldAs(f, "color", &l.Color)
		fieldAs(f, "icon", &l.Icon)
		fieldAs(f, "deleted", &l.Deleted)
		fieldAs(f, "trashed", &l.trashed)
		if (withDeleted || !l.Deleted) && inScope(ctx, l.ID) {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

// APIList is one list, ErrNotFound if the person cannot see it (or it is deleted).
func (s *Store) APIList(ctx context.Context, userID, listID string) (RList, error) {
	if !merge.ValidID(listID) {
		return RList{}, ErrNotFound
	}
	ls, err := s.APILists(ctx, userID)
	if err != nil {
		return RList{}, err
	}
	for _, l := range ls {
		if l.ID == listID {
			return l, nil
		}
	}
	return RList{}, ErrNotFound
}

// TaskFilter narrows a list of tasks. Zero values mean "any".
type TaskFilter struct {
	Done      *bool
	DueBefore string // YYYY-MM-DD, tasks due before it
	DueAfter  string // tasks due after it
	Assignee  string // a person's id
	Category  string
	Parent    string // "" or "any": all; "top": only top-level; otherwise the id of the parent
	Q         string // words in the title or notes
}

func (f TaskFilter) keep(t RTask) bool {
	if f.Done != nil && t.Completed != *f.Done {
		return false
	}
	if f.DueBefore != "" && (t.Due == nil || *t.Due >= f.DueBefore) {
		return false
	}
	if f.DueAfter != "" && (t.Due == nil || *t.Due <= f.DueAfter) {
		return false
	}
	if f.Assignee != "" && (t.Assignee == nil || *t.Assignee != f.Assignee) {
		return false
	}
	if f.Category != "" && (t.CategoryID == nil || *t.CategoryID != f.Category) {
		return false
	}
	switch f.Parent {
	case "", "any":
	case "top":
		if t.ParentID != nil {
			return false
		}
	default:
		if t.ParentID == nil || *t.ParentID != f.Parent {
			return false
		}
	}
	if f.Q != "" {
		q := strings.ToLower(f.Q)
		if !strings.Contains(strings.ToLower(t.Title), q) && !strings.Contains(strings.ToLower(t.Notes), q) {
			return false
		}
	}
	return true
}

// MaxPage is the most items a page of the public API holds.
const MaxPage = 200

func pageCursor(t RTask) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.Position + "\x00" + t.ID))
}

func afterCursor(cursor string) (pos, id string, err error) {
	b, e := base64.RawURLEncoding.DecodeString(cursor)
	if e != nil {
		return "", "", fmt.Errorf("%w: that cursor is not one this API gave", ErrBadRequest)
	}
	pos, id, ok := strings.Cut(string(b), "\x00")
	if !ok {
		return "", "", fmt.Errorf("%w: that cursor is not one this API gave", ErrBadRequest)
	}
	return pos, id, nil
}

func (s *Store) listEntities(ctx context.Context, listID, typ string) ([]RTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, fields FROM entities WHERE type=$1 AND list_id=$2`, typ, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RTask{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		f, err := decodeFields(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, taskFrom(id, listID, f))
	}
	return out, rows.Err()
}

// APITasks is a page of a list's tasks in the list's own order. Paging is by position and id, so a page is never
// skipped or repeated when tasks are added or removed between pages.
func (s *Store) APITasks(ctx context.Context, userID, listID string, f TaskFilter, cursor string, limit int) ([]RTask, string, error) {
	if _, err := s.APIList(ctx, userID, listID); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, MaxPage)
	all, err := s.listEntities(ctx, listID, merge.TypeTask)
	if err != nil {
		return nil, "", err
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Position != all[j].Position {
			return all[i].Position < all[j].Position
		}
		return all[i].ID < all[j].ID
	})
	var afterPos, afterID string
	if cursor != "" {
		if afterPos, afterID, err = afterCursor(cursor); err != nil {
			return nil, "", err
		}
	}
	out := []RTask{}
	next := ""
	for _, t := range all {
		if t.Deleted || !f.keep(t) {
			continue
		}
		if cursor != "" && (t.Position < afterPos || (t.Position == afterPos && t.ID <= afterID)) {
			continue
		}
		if len(out) == limit {
			next = pageCursor(out[len(out)-1])
			break
		}
		out = append(out, t)
	}
	return out, next, nil
}

// APITask is one task. ErrNotFound if the person cannot see it, it is deleted, or it does not exist.
func (s *Store) APITask(ctx context.Context, userID, taskID string) (RTask, error) {
	t, err := s.taskAnywhere(ctx, userID, taskID)
	if err != nil {
		return RTask{}, err
	}
	if t.Deleted {
		return RTask{}, ErrNotFound
	}
	return t, nil
}

// taskAnywhere finds a task by id among the lists the person can see (deleted ones included).
func (s *Store) taskAnywhere(ctx context.Context, userID, taskID string) (RTask, error) {
	if !merge.ValidID(taskID) {
		return RTask{}, ErrNotFound
	}
	var listID string
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT list_id::text, fields FROM entities WHERE type='task' AND id=$1`, taskID).Scan(&listID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return RTask{}, ErrNotFound
	}
	if err != nil {
		return RTask{}, err
	}
	if _, err := listRole(ctx, s.db, listID, userID); err != nil {
		return RTask{}, err
	}
	f, err := decodeFields(raw)
	if err != nil {
		return RTask{}, err
	}
	return taskFrom(taskID, listID, f), nil
}

// APICategories are a list's live categories in their order.
func (s *Store) APICategories(ctx context.Context, userID, listID string) ([]RCategory, error) {
	if _, err := s.APIList(ctx, userID, listID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, fields FROM entities WHERE type='category' AND list_id=$1`, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RCategory{}
	for rows.Next() {
		var c RCategory
		var raw []byte
		if err := rows.Scan(&c.ID, &raw); err != nil {
			return nil, err
		}
		f, err := decodeFields(raw)
		if err != nil {
			return nil, err
		}
		var deleted bool
		fieldAs(f, "deleted", &deleted)
		if deleted {
			continue
		}
		c.ListID = listID
		fieldAs(f, "name", &c.Name)
		fieldAs(f, "color", &c.Color)
		fieldAs(f, "position", &c.Position)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].ID < out[j].ID
	})
	return out, rows.Err()
}

// APIReminders are the caller's own reminders on a task. Nobody else's are ever shown.
func (s *Store) APIReminders(ctx context.Context, userID, taskID string) ([]RReminder, error) {
	if _, err := s.APITask(ctx, userID, taskID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, fields FROM entities WHERE type='reminder' AND owner_id=$1 AND fields->'task_id'->>'value' = $2 ORDER BY id`, userID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RReminder{}
	for rows.Next() {
		r := RReminder{TaskID: taskID, RepeatDays: []int{}}
		var raw []byte
		if err := rows.Scan(&r.ID, &raw); err != nil {
			return nil, err
		}
		f, err := decodeFields(raw)
		if err != nil {
			return nil, err
		}
		var deleted bool
		fieldAs(f, "deleted", &deleted)
		if deleted {
			continue
		}
		fieldAs(f, "remind_at", &r.RemindAt)
		fieldAs(f, "repeat", &r.Repeat)
		fieldAs(f, "repeat_days", &r.RepeatDays)
		if r.RepeatDays == nil {
			r.RepeatDays = []int{}
		}
		fieldAs(f, "tz", &r.TZ)
		fieldAs(f, "tz_mode", &r.TZMode)
		fieldAs(f, "wall", &r.Wall)
		fieldAs(f, "on_due", &r.OnDue)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Changes is what changed since a cursor (none: everything the person can see), including deletions, and the cursor
// to ask with next time. It is the sync's own pull, shown as tasks and lists.
type Changes struct {
	Lists   []RList  `json:"lists"`
	Tasks   []RTask  `json:"tasks"`
	Removed []string `json:"removed"`
	Cursor  string   `json:"cursor"`
}

func (s *Store) APIChanges(ctx context.Context, userID, cursor string) (Changes, error) {
	cursors := map[string]int64{}
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(b, &cursors) != nil {
			return Changes{}, fmt.Errorf("%w: that cursor is not one this API gave", ErrBadRequest)
		}
	}
	pr, err := s.Pull(ctx, userID, cursors)
	if err != nil {
		return Changes{}, err
	}
	out := Changes{Lists: []RList{}, Tasks: []RTask{}}
	next := map[string]int64{}
	roles := map[string]ListInfo{}
	for _, li := range pr.Lists {
		if !inScope(ctx, li.ID) {
			continue
		}
		next[li.ID] = li.Version
		roles[li.ID] = li
	}
	removed := []string{}
	for _, id := range pr.Removed {
		if inScope(ctx, id) { // what is removed is a list the person lost: say so only for lists the key reaches
			removed = append(removed, id)
		}
	}
	out.Removed = removed
	for _, e := range pr.Entities {
		if !inScope(ctx, e.ListID) {
			continue
		}
		switch e.Type {
		case merge.TypeTask:
			out.Tasks = append(out.Tasks, taskFrom(e.ID, e.ListID, e.Fields))
		case merge.TypeList:
			li := roles[e.ListID]
			l := RList{ID: e.ID, Role: li.Role, Owner: li.Owner, Shared: len(li.Members) > 0}
			fieldAs(e.Fields, "name", &l.Name)
			fieldAs(e.Fields, "color", &l.Color)
			fieldAs(e.Fields, "icon", &l.Icon)
			fieldAs(e.Fields, "deleted", &l.Deleted)
			out.Lists = append(out.Lists, l)
		}
	}
	b, _ := json.Marshal(next)
	out.Cursor = base64.RawURLEncoding.EncodeToString(b)
	return out, nil
}

// ---- writes ----

// NewListIn is what a person gives to make a list.
type NewListIn struct {
	ID, Name, Color, Icon string
}

// APICreateList makes a list the person owns. A repeat with the same id returns the list that is already there.
func (s *Store) APICreateList(ctx context.Context, userID string, in NewListIn) (RList, bool, error) {
	if Limited(ctx) {
		return RList{}, false, ErrForbidden // a key limited to some lists cannot make another
	}
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	if !merge.ValidID(in.ID) {
		return RList{}, false, bad("bad id")
	}
	if l, err := s.APIList(ctx, userID, in.ID); err == nil {
		return l, true, nil
	}
	f := map[string]merge.FieldState{"name": s.serverField(jsonString(strings.TrimSpace(in.Name)))}
	if in.Color != "" {
		f["color"] = s.serverField(jsonString(in.Color))
	}
	if in.Icon != "" {
		f["icon"] = s.serverField(jsonString(in.Icon))
	}
	if err := s.serverWrite(ctx, userID, []merge.Change{{Type: merge.TypeList, ID: in.ID, Fields: f}}); err != nil {
		return RList{}, false, err
	}
	l, err := s.APIList(ctx, userID, in.ID)
	return l, false, err
}

// APIPatchList changes a list's name, colour or icon (only its owner may).
func (s *Store) APIPatchList(ctx context.Context, userID, listID string, patch map[string]json.RawMessage) (RList, error) {
	if _, err := s.APIList(ctx, userID, listID); err != nil {
		return RList{}, err
	}
	if len(patch) > 0 {
		if err := s.serverEdit(ctx, userID, merge.TypeList, listID, patch); err != nil {
			return RList{}, err
		}
	}
	return s.APIList(ctx, userID, listID)
}

// APIDeleteList moves a list to the Trash, as the app does.
func (s *Store) APIDeleteList(ctx context.Context, userID, listID string) error {
	if _, err := s.APIList(ctx, userID, listID); err != nil {
		return err
	}
	return s.serverEdit(ctx, userID, merge.TypeList, listID, map[string]json.RawMessage{"deleted": json.RawMessage("true"), "trashed": json.RawMessage("true")})
}

// NewTaskIn is a task to make. Fields left out keep their defaults.
type NewTaskIn struct {
	ID       string
	ParentID string
	AtTop    bool
	Fields   map[string]json.RawMessage // by stored name (title, description, due_date, ...)
}

// APICreateTask adds a task, or a subtask of ParentID, at the end of its level (or the top). A repeat with the same id
// returns the task that is already there, so a retry never makes two.
func (s *Store) APICreateTask(ctx context.Context, userID, listID string, in NewTaskIn) (RTask, bool, error) {
	if in.ID == "" {
		in.ID = uuid.NewString()
	}
	if !merge.ValidID(in.ID) {
		return RTask{}, false, bad("bad id")
	}
	if t, err := s.taskAnywhere(ctx, userID, in.ID); err == nil {
		if t.ListID != listID {
			return RTask{}, false, bad("that id is already used")
		}
		return t, true, nil
	}
	if _, err := s.APIList(ctx, userID, listID); err != nil {
		return RTask{}, false, err
	}
	edge, err := s.edgePosition(ctx, listID, in.ParentID, !in.AtTop)
	if err != nil {
		return RTask{}, false, err
	}
	var pos string
	if in.AtTop {
		pos, err = fracBetween("", edge)
	} else {
		pos, err = fracBetween(edge, "")
	}
	if err != nil {
		return RTask{}, false, err
	}
	f := map[string]merge.FieldState{
		"list_id":   s.serverField(jsonString(listID)),
		"parent_id": s.serverField(json.RawMessage("null")),
		"position":  s.serverField(jsonString(pos)),
	}
	if in.ParentID != "" {
		f["parent_id"] = s.serverField(jsonString(in.ParentID))
	}
	for k, v := range in.Fields {
		f[k] = s.serverField(v)
	}
	if err := s.serverWrite(ctx, userID, []merge.Change{{Type: merge.TypeTask, ID: in.ID, Fields: f}}); err != nil {
		return RTask{}, false, err
	}
	t, err := s.APITask(ctx, userID, in.ID)
	return t, false, err
}

// APIPatchTask changes the fields given, leaving the others alone. ifMatch, when not empty, must be the task's etag.
// Completing a task is done as the app does it (a repeating task moves to its next date, subtasks follow), so
// "completed": true is not a plain field write.
func (s *Store) APIPatchTask(ctx context.Context, userID, taskID, ifMatch string, patch map[string]json.RawMessage) (RTask, error) {
	t, err := s.APITask(ctx, userID, taskID)
	if err != nil {
		return RTask{}, err
	}
	if ifMatch != "" && ifMatch != t.ETag {
		return RTask{}, ErrPrecondition
	}
	complete := false
	if v, ok := patch["completed"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil && b && !t.Completed {
			complete = true
			delete(patch, "completed")
		}
	}
	if len(patch) > 0 {
		if err := s.serverEdit(ctx, userID, merge.TypeTask, taskID, patch); err != nil {
			return RTask{}, err
		}
	}
	if complete {
		if err := s.CompleteTask(ctx, userID, t.ListID, taskID); err != nil {
			return RTask{}, err
		}
	}
	return s.APITask(ctx, userID, taskID)
}

// APIDeleteTask moves a task (and what is under it) to the Trash, as the app does.
func (s *Store) APIDeleteTask(ctx context.Context, userID, taskID string) error {
	if _, err := s.APITask(ctx, userID, taskID); err != nil {
		return err
	}
	return s.serverEdit(ctx, userID, merge.TypeTask, taskID, map[string]json.RawMessage{"deleted": json.RawMessage("true"), "trashed": json.RawMessage("true")})
}

// APICreateReminder adds one of the caller's own reminders to a task; the same id twice is the same reminder.
func (s *Store) APICreateReminder(ctx context.Context, userID, taskID, id string, fields map[string]json.RawMessage) (RReminder, error) {
	if _, err := s.APITask(ctx, userID, taskID); err != nil {
		return RReminder{}, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	if !merge.ValidID(id) {
		return RReminder{}, bad("bad id")
	}
	existing, err := s.APIReminders(ctx, userID, taskID)
	if err != nil {
		return RReminder{}, err
	}
	for _, r := range existing {
		if r.ID == id {
			return r, nil
		}
	}
	f := map[string]merge.FieldState{"task_id": s.serverField(jsonString(taskID))}
	for k, v := range fields {
		f[k] = s.serverField(v)
	}
	if err := s.serverWrite(ctx, userID, []merge.Change{{Type: merge.TypeReminder, ID: id, Fields: f}}); err != nil {
		return RReminder{}, err
	}
	after, err := s.APIReminders(ctx, userID, taskID)
	if err != nil {
		return RReminder{}, err
	}
	for _, r := range after {
		if r.ID == id {
			return r, nil
		}
	}
	return RReminder{}, ErrNotFound
}

// APIDeleteReminder removes one of the caller's own reminders.
func (s *Store) APIDeleteReminder(ctx context.Context, userID, reminderID string) error {
	if !merge.ValidID(reminderID) {
		return ErrNotFound
	}
	if _, err := s.ownReminder(ctx, userID, reminderID, "deleted"); err != nil {
		return err
	}
	return s.serverEdit(ctx, userID, merge.TypeReminder, reminderID, map[string]json.RawMessage{"deleted": json.RawMessage("true")})
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrBadRequest}, a...)...)
}
