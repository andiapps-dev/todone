package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"todone-web-api/internal/merge"
)

// ChangeResult is the outcome of one pushed change. Each change succeeds or
// is rejected on its own, so one bad change never blocks the client's queue.
type ChangeResult struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	Conflicts int    `json:"conflicts,omitempty"`
}

func reject(r *ChangeResult, format string, a ...any) {
	r.OK, r.Error = false, fmt.Sprintf(format, a...)
}

func fieldString(c merge.Change, name string) (string, bool) {
	f, ok := c.Fields[name]
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal(f.Value, &s) != nil {
		return "", false
	}
	return s, true
}

// resolveList finds which list a change belongs to, without trusting the
// client further than needed: it is re-checked against the stored row under
// the list lock. batch holds the lists of entities created earlier in the
// same push: a device that creates a task and edits it offline sends both
// together, and the edit must find the task that is only about to exist.
// refusal is a change the server will not take (it names something that is not there, or is malformed). Any other
// error from resolveList is the database failing, which must not be told to the device as "refused": a refused
// change is dropped from its queue, so a passing outage would lose what the person typed.
type refusal string

func (r refusal) Error() string { return string(r) }

func (s *Store) resolveList(ctx context.Context, c merge.Change, batch map[[2]string]string) (string, error) {
	if _, ok := merge.Schemas[c.Type]; !ok {
		return "", refusal(fmt.Sprintf("unknown entity type %q", c.Type))
	}
	if !merge.ValidID(c.ID) {
		return "", refusal(fmt.Sprintf("invalid id %q", c.ID))
	}
	switch c.Type {
	case merge.TypeList:
		return c.ID, nil
	case merge.TypeTask:
		if l, ok := fieldString(c, "list_id"); ok {
			return l, nil
		}
	case merge.TypeListPref:
		if l, ok := fieldString(c, "list_id"); ok {
			return l, nil
		}
	case merge.TypeCategory, merge.TypeAttachment:
		if l, ok := fieldString(c, "list_id"); ok {
			return l, nil
		}
	case merge.TypeReminder:
		if t, ok := fieldString(c, "task_id"); ok {
			if l, ok := batch[[2]string{merge.TypeTask, t}]; ok {
				return l, nil
			}
			var l string
			err := s.db.QueryRowContext(ctx, `SELECT list_id FROM entities WHERE type='task' AND id=$1`, t).Scan(&l)
			if errors.Is(err, sql.ErrNoRows) {
				return "", refusal("task not found")
			}
			return l, err
		}
	}
	// An update that omits the immutable list reference: look the entity up.
	if l, ok := batch[[2]string{c.Type, c.ID}]; ok {
		return l, nil
	}
	var l string
	err := s.db.QueryRowContext(ctx, `SELECT list_id FROM entities WHERE type=$1 AND id=$2`, c.Type, c.ID).Scan(&l)
	if errors.Is(err, sql.ErrNoRows) {
		return "", refusal("unknown entity")
	}
	return l, err
}

// Push applies a device's queued changes on behalf of userID. Results are in
// the same order as changes.
func (s *Store) Push(ctx context.Context, userID string, changes []merge.Change) ([]ChangeResult, error) {
	results := make([]ChangeResult, len(changes))
	groups := map[string][]int{}
	var order []string
	batch := map[[2]string]string{}
	for i, c := range changes {
		results[i] = ChangeResult{Type: c.Type, ID: c.ID}
		listID, err := s.resolveList(ctx, c, batch)
		var refused refusal
		if errors.As(err, &refused) {
			reject(&results[i], "%v", err)
			continue
		}
		if err != nil {
			return results, err
		}
		if _, known := batch[[2]string{c.Type, c.ID}]; !known {
			batch[[2]string{c.Type, c.ID}] = listID
		}
		if _, seen := groups[listID]; !seen {
			order = append(order, listID)
		}
		groups[listID] = append(groups[listID], i)
	}
	var assigned []Assignment
	for _, listID := range order {
		if err := s.pushList(ctx, userID, listID, groups[listID], changes, results, &assigned); err != nil {
			return results, err
		}
	}
	if len(assigned) > 0 && s.onAssigned != nil {
		s.onAssigned(assigned) // after commit; it must not block
	}
	return results, nil
}

// Assignment is a task that was just given to someone by somebody else.
type Assignment struct {
	ListID     string
	TaskID     string
	Title      string
	AssigneeID string
	ByID       string
}

// SetAssignHandler registers a callback invoked (after commit, once per push) with the tasks that were just given
// to someone other than the person who made the change. It must not block.
func (s *Store) SetAssignHandler(f func([]Assignment)) { s.onAssigned = f }

func (s *Store) pushList(ctx context.Context, userID, listID string, idxs []int, changes []merge.Change, results []ChangeResult, assigned *[]Assignment) error {
	if !merge.ValidID(listID) {
		for _, i := range idxs {
			reject(&results[i], "invalid list id")
		}
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Lock (or create) the list row. Everything below is serialised per list,
	// which is what makes the version counter gap-free in commit order.
	var owner string
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT owner_id, version FROM lists WHERE id=$1 FOR UPDATE`, listID).Scan(&owner, &version)
	if errors.Is(err, sql.ErrNoRows) {
		creating := false
		for _, i := range idxs {
			if changes[i].Type == merge.TypeList && changes[i].ID == listID {
				creating = true
			}
		}
		if !creating {
			for _, i := range idxs {
				reject(&results[i], "list not found")
			}
			return nil
		}
		// ON CONFLICT covers two devices creating the same list at once.
		if _, err := tx.ExecContext(ctx, `INSERT INTO lists(id, owner_id) VALUES($1,$2) ON CONFLICT (id) DO NOTHING`, listID, userID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT owner_id, version FROM lists WHERE id=$1 FOR UPDATE`, listID).Scan(&owner, &version); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	role, err := listRole(ctx, tx, listID, userID)
	if errors.Is(err, ErrNotFound) {
		for _, i := range idxs {
			reject(&results[i], "list not found") // same answer as "does not exist"
		}
		return nil
	}
	if err != nil {
		return err
	}

	newVersion := version + 1
	bumped := false
	var fresh []Assignment // reported only once the transaction has committed
	now := s.now()

	for _, i := range idxs {
		c, res := changes[i], &results[i]

		switch c.Type {
		case merge.TypeList:
			if role != "owner" {
				reject(res, "only the list owner can change the list")
				continue
			}
		case merge.TypeTask:
			if role == "viewer" {
				reject(res, "this list is read-only for you")
				continue
			}
		case merge.TypeCategory:
			if role == "viewer" {
				reject(res, "this list is read-only for you")
				continue
			}
			if role == "helper" {
				reject(res, "a helper cannot change a list's categories")
				continue
			}
		case merge.TypeAttachment:
			if msg := attachmentRefusal(role, userID, nil, c); msg != "" {
				reject(res, "%s", msg)
				continue
			}
		}

		if c.Type == merge.TypeTask {
			if f, has := c.Fields["assignee"]; has && string(f.Value) != "null" { // a task can only be given to someone who can work on the list
				who := mustString(f.Value)
				var n int
				if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM (SELECT owner_id::text AS u FROM lists WHERE id=$1
UNION SELECT user_id::text FROM list_members WHERE list_id=$1 AND role IN ('editor','helper')) m WHERE u=$2`, listID, who).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					reject(res, "that person cannot work on this list") // a viewer, or not on it at all
					continue
				}
			}
		}

		existing, entOwner, entList, err := loadEntity(ctx, tx, c.Type, c.ID)
		if err != nil {
			return err
		}
		if existing != nil && entList != listID {
			// Claimed list differs from where the entity really lives: this
			// is the cross-list write an editor of one list must not get.
			reject(res, "entity belongs to a different list")
			continue
		}
		if existing != nil && merge.Personal(c.Type) && entOwner != userID {
			// A reminder made for someone is theirs to answer: tick off, snooze, move or remove, but not to hand on.
			if _, hands := c.Fields["for_user"]; c.Type != merge.TypeReminder || hands || mustString(existing.Fields["for_user"].Value) != userID {
				reject(res, "reminder belongs to someone else")
				continue
			}
		}
		if c.Type == merge.TypeReminder {
			if msg, err := s.reminderForRefusal(ctx, tx, role, userID, listID, c); err != nil {
				return err
			} else if msg != "" {
				reject(res, "%s", msg)
				continue
			}
		}

		if c.Type == merge.TypeAttachment && existing != nil {
			if msg := attachmentRefusal(role, userID, existing, c); msg != "" {
				reject(res, "%s", msg)
				continue
			}
			// A row the Trash emptied has lost what it was: it cannot be filled in again with another file.
			if existing.Fields["sha256"].Stamp == "" {
				reject(res, "that file is gone")
				continue
			}
			// Putting a removed file back needs the room a new one would.
			if f, ok := c.Fields["deleted"]; ok && !isTrue(f) && isTrue(existing.Fields["deleted"]) {
				if msg, err := s.attachmentRoom(ctx, tx, listID, mustString(existing.Fields["task_id"].Value)); err != nil {
					return err
				} else if msg != "" {
					reject(res, "%s", msg)
					continue
				}
			}
		}
		if role == "helper" && c.Type == merge.TypeTask {
			// A helper acts on tasks that are already there, and only on certain fields of them.
			if existing == nil {
				reject(res, "a helper cannot add tasks")
				continue
			}
			if msg := merge.HelperRefusal(c); msg != "" {
				reject(res, "%s", msg)
				continue
			}
		}
		if existing == nil {
			if msg, err := s.checkCreate(ctx, tx, userID, listID, c); err != nil {
				return err
			} else if msg != "" {
				reject(res, "%s", msg)
				continue
			}
		}

		// Tag every value with its author. Copy first: never mutate the caller's change.
		tagged := merge.Change{Type: c.Type, ID: c.ID, Fields: make(map[string]merge.FieldState, len(c.Fields))}
		for k, f := range c.Fields {
			f.By = userID
			f.At = 0
			if k == "deleted" && isTrue(f) {
				f.At = s.now().UnixMilli()
			}
			tagged.Fields[k] = f
		}
		prevAssignee := ""
		if existing != nil {
			if f, ok := existing.Fields["assignee"]; ok {
				prevAssignee = mustString(f.Value)
			}
		}
		out, err := merge.Apply(existing, tagged, now)
		if err != nil {
			reject(res, "%v", err)
			continue
		}
		res.OK = true
		// A task given to a different person: what was made for the one who had it goes to the one who has it now.
		if c.Type == merge.TypeTask && out.Changed {
			if f, ok := out.Row.Fields["assignee"]; ok {
				if who := mustString(f.Value); who != "" && who != prevAssignee {
					if err := s.followAssignee(ctx, tx, userID, listID, c.ID, who, newVersion); err != nil {
						return err
					}
				}
			}
		}
		// A task given to someone else: the value that won is a different person than before, and not the one pushing.
		if c.Type == merge.TypeTask && out.Changed {
			if f, ok := out.Row.Fields["assignee"]; ok {
				if who := mustString(f.Value); who != "" && who != prevAssignee && who != userID {
					fresh = append(fresh, Assignment{ListID: listID, TaskID: c.ID, Title: mustString(out.Row.Fields["title"].Value), AssigneeID: who, ByID: userID})
				}
			}
		}

		if out.Changed {
			fieldsJSON, err := json.Marshal(out.Row.Fields)
			if err != nil {
				return err
			}
			var ownerArg any
			if merge.Personal(c.Type) {
				ownerArg = userID
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO entities(type,id,list_id,owner_id,fields,rev) VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT (type,id) DO UPDATE SET fields=EXCLUDED.fields, rev=EXCLUDED.rev`,
				c.Type, c.ID, listID, ownerArg, fieldsJSON, newVersion); err != nil {
				return err
			}
			bumped = true
			switch c.Type {
			case merge.TypeTask:
				err = s.recordHistory(ctx, tx, userID, listID, existing, &out.Row, tagged)
			case merge.TypeReminder:
				err = s.recordReminder(ctx, tx, userID, listID, existing, &out.Row, tagged)
			case merge.TypeAttachment:
				err = s.recordAttachment(ctx, tx, userID, listID, existing, &out.Row, tagged)
			}
			if err != nil {
				return err
			}
		}
		for _, cf := range out.Conflicts {
			if !merge.ValidID(cf.Loser.By) {
				continue // value predates author tracking; nobody to tell
			}
			r, err := tx.ExecContext(ctx, `
INSERT INTO conflicts(list_id,entity_type,entity_id,field,loser_user,loser_value,loser_stamp,winner_value,winner_stamp)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (entity_type,entity_id,field,loser_stamp) DO NOTHING`,
				listID, c.Type, c.ID, cf.Field, cf.Loser.By, []byte(cf.Loser.Value), string(cf.Loser.Stamp), []byte(cf.Winner.Value), string(cf.Winner.Stamp))
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 1 {
				res.Conflicts++
			}
		}
	}

	if bumped {
		if _, err := tx.ExecContext(ctx, `UPDATE lists SET version=$2 WHERE id=$1`, listID, newVersion); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if bumped {
		s.emit(Event{ListID: listID, Version: newVersion}) // after commit: readers can already see it
	}
	*assigned = append(*assigned, fresh...)
	return nil
}

// followAssignee points the reminders that were made for someone at the person a task has just been given to, so a
// reminder made for "whoever has this" goes on being theirs when the task changes hands. Every reminder that names a
// person is moved, deleted ones too (so the new assignee's copy is brought up to date, not left as it was last time they
// had the task), and one made by the new assignee for themselves is left naming them, which reads as their own. A task
// given to no one moves nothing: such a reminder is delivered to whoever set it until the task has someone again.
// Written with the server's clock after what it replaces, so it wins.
func (s *Store) followAssignee(ctx context.Context, tx *sql.Tx, userID, listID, taskID, to string, rev int64) error {
	rows, err := tx.QueryContext(ctx, `
SELECT id::text, fields FROM entities
WHERE type='reminder' AND list_id=$1 AND fields->'task_id'->>'value'=$2
  AND COALESCE(fields->'for_user'->>'value','') <> '' AND fields->'for_user'->>'value' <> $3`, listID, taskID, to)
	if err != nil {
		return err
	}
	type item struct {
		id     string
		fields map[string]merge.FieldState
	}
	var items []item
	for rows.Next() {
		var it item
		var raw []byte
		if err := rows.Scan(&it.id, &raw); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal(raw, &it.fields); err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, it := range items {
		prev := string(it.fields["for_user"].Stamp)
		it.fields["for_user"] = merge.FieldState{Value: jsonString(to), Stamp: merge.Stamp(s.stampAfter(prev)), Base: merge.Stamp(prev), By: userID}
		raw, err := json.Marshal(it.fields)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE entities SET fields=$1, rev=$2 WHERE type='reminder' AND id=$3`, raw, rev, it.id); err != nil {
			return err
		}
	}
	return nil
}

// canWorkOn: the person owns the list or is an editor or helper on it (the ones a task can be given to, and a reminder
// can be made for).
func canWorkOn(ctx context.Context, tx *sql.Tx, listID, who string) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM (SELECT owner_id::text AS u FROM lists WHERE id=$1
UNION SELECT user_id::text FROM list_members WHERE list_id=$1 AND role IN ('editor','helper')) m WHERE u=$2`, listID, who).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// reminderForRefusal checks whom a reminder is being made for: a person who can work on the list (the setter too, which
// means "whoever has this task"), made by someone who can too (a viewer may only remind themselves, with no one named).
func (s *Store) reminderForRefusal(ctx context.Context, tx *sql.Tx, role, userID, listID string, c merge.Change) (string, error) {
	f, has := c.Fields["for_user"]
	if !has || string(f.Value) == "null" {
		return "", nil
	}
	who := mustString(f.Value)
	// Naming oneself means "whoever has this task, and me until someone does": the same checks, so a viewer (who can be
	// given no task) and someone no longer on the list cannot.
	if role == "viewer" {
		return "this list is read-only for you", nil
	}
	ok, err := canWorkOn(ctx, tx, listID, who)
	if err != nil {
		return "", err
	}
	if !ok {
		return "that person cannot work on this list", nil
	}
	return "", nil
}

// checkCreate enforces the structural rules that need other rows: the
// three-level limit and that a reminder points at a real task in this list.
// It returns a user-facing rejection message, or "" if fine.
func (s *Store) checkCreate(ctx context.Context, tx *sql.Tx, userID, listID string, c merge.Change) (string, error) {
	switch c.Type {
	case merge.TypeList:
		if c.ID != listID {
			return "list id mismatch", nil
		}
	case merge.TypeTask:
		if l, _ := fieldString(c, "list_id"); l != listID {
			return "list mismatch", nil
		}
		if p, ok := c.Fields["parent_id"]; ok && string(p.Value) != "null" {
			parent, _, pList, err := loadEntity(ctx, tx, merge.TypeTask, mustString(p.Value))
			if err != nil {
				return "", err
			}
			if parent == nil || pList != listID {
				return "parent task not found in this list", nil
			}
			depth, err := taskDepth(ctx, tx, parent, listID)
			if err != nil {
				return "", err
			}
			if depth+1 > merge.MaxTaskDepth {
				return fmt.Sprintf("tasks can be nested at most %d levels deep", merge.MaxTaskDepth), nil
			}
		}
	case merge.TypeCategory:
		if l, _ := fieldString(c, "list_id"); l != listID {
			return "list mismatch", nil
		}
		var n int
		if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM entities WHERE type='category' AND list_id=$1 AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, listID).Scan(&n); err != nil {
			return "", err
		}
		if n >= merge.MaxCategories {
			return fmt.Sprintf("a list can have at most %d categories", merge.MaxCategories), nil
		}
	case merge.TypeAttachment:
		return s.checkAttachmentCreate(ctx, tx, userID, listID, c)
	case merge.TypeListPref:
		if l, _ := fieldString(c, "list_id"); l != listID {
			return "list mismatch", nil
		}
		if c.ID != merge.ListPrefID(userID, listID) {
			return "a list's settings must use your own settings id", nil
		}
	case merge.TypeReminder:
		t, _ := fieldString(c, "task_id")
		var l string
		err := tx.QueryRowContext(ctx, `SELECT list_id FROM entities WHERE type='task' AND id=$1`, t).Scan(&l)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && l != listID) {
			return "task not found in this list", nil
		}
		if err != nil {
			return "", err
		}
		// Reminder ids derive from (person, task), so anyone on the list can work
		// out someone else's. Creating a row under it first would stop that person
		// ever setting a reminder on this task: refuse the id for everyone but them.
		aud, err := audienceOf(ctx, tx, listID)
		if err != nil {
			return "", err
		}
		for _, other := range aud {
			if other != userID && c.ID == merge.ReminderID(other, t) {
				return "that reminder id belongs to someone else", nil
			}
		}
	}
	return "", nil
}

func mustString(v json.RawMessage) string {
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}

// parentOf returns a task row's parent id, or "" for a task directly in its list.
func parentOf(r *merge.Row) string {
	p, ok := r.Fields["parent_id"]
	if !ok || string(p.Value) == "null" {
		return ""
	}
	return mustString(p.Value)
}

// taskDepth is how many levels down a task sits: 1 for a task directly in its list, 2 for its subtask, and so
// on. It walks up through the parents (a task's parent never changes, so this cannot change under us). A parent
// that is missing or in another list ends the walk there; a chain longer than any legal one (corrupt data) is
// reported as deeper than allowed, so nothing more is ever hung under it.
func taskDepth(ctx context.Context, tx *sql.Tx, row *merge.Row, listID string) (int, error) {
	depth := 1
	for p := parentOf(row); p != ""; p = parentOf(row) {
		if depth > merge.MaxTaskDepth {
			return depth, nil
		}
		next, _, pList, err := loadEntity(ctx, tx, merge.TypeTask, p)
		if err != nil {
			return 0, err
		}
		if next == nil || pList != listID {
			return depth, nil
		}
		row = next
		depth++
	}
	return depth, nil
}

func loadEntity(ctx context.Context, tx *sql.Tx, typ, id string) (row *merge.Row, owner, listID string, err error) {
	var raw []byte
	var ownerNS sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT list_id, owner_id, fields FROM entities WHERE type=$1 AND id=$2`, typ, id).Scan(&listID, &ownerNS, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	fields := map[string]merge.FieldState{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, "", "", err
	}
	return &merge.Row{Type: typ, ID: id, Fields: fields}, ownerNS.String, listID, nil
}

// ---- pull ----

type Member struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type ListInfo struct {
	ID      string   `json:"id"`
	Owner   Member   `json:"owner"`
	Role    string   `json:"role"` // the caller's role
	Version int64    `json:"version"`
	Members []Member `json:"members"`
}

type EntityOut struct {
	Type   string                      `json:"type"`
	ID     string                      `json:"id"`
	ListID string                      `json:"listId"`
	Fields map[string]merge.FieldState `json:"fields"`
	Rev    int64                       `json:"rev"`
}

type PullResult struct {
	Lists    []ListInfo  `json:"lists"`
	Entities []EntityOut `json:"entities"`
	// Removed are lists the client holds but can no longer see (unshared or
	// gone); it should delete its local copy.
	Removed []string `json:"removed"`
}

// Pull returns everything that changed since the client's per-list cursors.
// A list with no cursor is returned in full. It reads from one snapshot, so
// the returned versions match the returned rows exactly.
func (s *Store) Pull(ctx context.Context, userID string, cursors map[string]int64) (PullResult, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return PullResult{}, err
	}
	defer tx.Rollback()

	out := PullResult{Lists: []ListInfo{}, Entities: []EntityOut{}, Removed: []string{}}

	rows, err := tx.QueryContext(ctx, `
SELECT l.id, l.version, l.owner_id, ou.username, ou.display_name,
       CASE WHEN l.owner_id = $1 THEN 'owner' ELSE m.role END
FROM lists l
JOIN users ou ON ou.id = l.owner_id
LEFT JOIN list_members m ON m.list_id = l.id AND m.user_id = $1
WHERE l.owner_id = $1 OR m.user_id = $1
ORDER BY l.created_at, l.id`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var li ListInfo
		if err := rows.Scan(&li.ID, &li.Version, &li.Owner.UserID, &li.Owner.Username, &li.Owner.DisplayName, &li.Role); err != nil {
			rows.Close()
			return out, err
		}
		li.Owner.Role = "owner"
		li.Members = []Member{}
		out.Lists = append(out.Lists, li)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	visible := map[string]bool{}
	for i := range out.Lists {
		li := &out.Lists[i]
		visible[li.ID] = true

		mrows, err := tx.QueryContext(ctx, `
SELECT u.id, u.username, u.display_name, m.role FROM list_members m JOIN users u ON u.id=m.user_id
WHERE m.list_id=$1 ORDER BY u.username`, li.ID)
		if err != nil {
			return out, err
		}
		for mrows.Next() {
			var m Member
			if err := mrows.Scan(&m.UserID, &m.Username, &m.DisplayName, &m.Role); err != nil {
				mrows.Close()
				return out, err
			}
			li.Members = append(li.Members, m)
		}
		mrows.Close()

		// Reminders and list settings are personal: other members never receive them.
		erows, err := tx.QueryContext(ctx, `
SELECT type, id, rev, fields FROM entities
WHERE list_id=$1 AND rev > $2 AND (type NOT IN ('reminder','listpref') OR owner_id = $3
  OR (type = 'reminder' AND fields->'for_user'->>'value' = $3::text))
ORDER BY rev, type, id`, li.ID, cursors[li.ID], userID)
		if err != nil {
			return out, err
		}
		for erows.Next() {
			var e EntityOut
			var raw []byte
			if err := erows.Scan(&e.Type, &e.ID, &e.Rev, &raw); err != nil {
				erows.Close()
				return out, err
			}
			e.ListID = li.ID
			if err := json.Unmarshal(raw, &e.Fields); err != nil {
				erows.Close()
				return out, err
			}
			out.Entities = append(out.Entities, e)
		}
		erows.Close()
		if err := erows.Err(); err != nil {
			return out, err
		}
	}

	for id := range cursors {
		if !visible[id] {
			out.Removed = append(out.Removed, id)
		}
	}
	sort.Strings(out.Removed)
	return out, nil
}
