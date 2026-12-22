package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

// What changed on a task, who changed it and when. Unlike everything else about a task this is not synced: devices
// ask for one task's history when someone opens it.

const (
	// HistoryKeep is how long a change stays in a task's history.
	HistoryKeep = 365 * 24 * time.Hour
	// HistoryPage is how many entries one request returns.
	HistoryPage = 50
	// historyJoin is how close together one person's edits to a task's title or notes must be to read as one change.
	historyJoin = 5 * time.Minute
	// historyMoves bounds how far back a task's moves are followed.
	historyMoves = 100
)

// historyFields are the task fields whose changes are recorded, each with the value an absent field stands for.
// Position is left out (dragging is not a change to the task), as are the fields that never change.
var historyFields = []struct{ name, zero string }{
	{"title", `""`}, {"description", `""`}, {"completed", `false`}, {"due_date", `null`}, {"assignee", `null`},
	{"category_id", `null`}, {"important", `false`}, {"on_top", `false`}, {"url", `null`}, {"deleted", `false`},
}

// joinedFields are saved as the person goes, so several edits close together are one change.
var joinedFields = map[string]bool{"title": true, "description": true}

type historyRecord struct {
	field    string
	old, new json.RawMessage
	stamp    hlc.Stamp
}

func valueOf(r *merge.Row, field, zero string) json.RawMessage {
	if f, ok := r.Fields[field]; ok {
		return f.Value
	}
	return json.RawMessage(zero)
}

// sameJSON compares two values by what they say, not how they are spaced.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

// repeatOf is how a task repeats, as one value: the three fields only mean something together.
func repeatOf(r *merge.Row) json.RawMessage {
	kind := mustString(valueOf(r, "repeat", `""`))
	if kind == "" {
		return json.RawMessage(`null`)
	}
	b, _ := json.Marshal(map[string]json.RawMessage{
		"repeat": valueOf(r, "repeat", `""`), "every": valueOf(r, "repeat_every", `1`), "days": valueOf(r, "repeat_days", `[]`),
		"until": valueOf(r, "repeat_until", `null`),
	})
	return b
}

// historyOf is what a change to an existing task amounts to, comparing the task before and after it was merged, so a
// change that was sent twice, or that lost to a newer one, records nothing.
func historyOf(before, after *merge.Row, c merge.Change) []historyRecord {
	var out []historyRecord
	// Ticking a repeating task moves it to its next date and leaves it open. That is one thing the person did.
	ticked := false
	if f, ok := c.Fields["last_done"]; ok {
		now, was := mustString(after.Fields["last_done"].Value), mustString(valueOf(before, "last_done", `null`))
		due, wasDue := mustString(valueOf(after, "due_date", `null`)), mustString(valueOf(before, "due_date", `null`))
		if now != "" && now >= was && due > wasDue && !sameJSON(valueOf(after, "completed", `false`), json.RawMessage(`true`)) {
			ticked = true
			out = append(out, historyRecord{"ticked", valueOf(before, "due_date", `null`), after.Fields["due_date"].Value, f.Stamp})
		}
	}
	for _, h := range historyFields {
		if ticked && h.name == "due_date" {
			continue
		}
		old, now := valueOf(before, h.name, h.zero), valueOf(after, h.name, h.zero)
		if !sameJSON(old, now) {
			out = append(out, historyRecord{h.name, old, now, after.Fields[h.name].Stamp})
		}
	}
	if old, now := repeatOf(before), repeatOf(after); !sameJSON(old, now) {
		var stamp hlc.Stamp
		for _, k := range []string{"repeat", "repeat_every", "repeat_days", "repeat_until"} {
			if f, ok := after.Fields[k]; ok && hlc.Compare(f.Stamp, stamp) > 0 {
				stamp = f.Stamp
			}
		}
		out = append(out, historyRecord{"repeat", old, now, stamp})
	}
	return out
}

// historyMade is when the person did something: by their device's stamp, never later than now.
func historyMade(stamp hlc.Stamp, now time.Time) time.Time {
	ms, _, _, err := hlc.Parse(stamp)
	if err != nil || time.UnixMilli(ms).After(now) {
		return now
	}
	return time.UnixMilli(ms)
}

// recordHistory writes what a change did to a task, in the change's own transaction. before is nil for a new task.
func (s *Store) recordHistory(ctx context.Context, tx *sql.Tx, userID, listID string, before, after *merge.Row, c merge.Change) error {
	now := s.now()
	var recs []historyRecord
	if before == nil {
		rec := historyRecord{field: "created", new: after.Fields["title"].Value, stamp: after.Fields["title"].Stamp}
		// A task moved from elsewhere is a new row that carries on an old one (see the field moved_from). Only a
		// task the person can see counts, so naming someone else's tells nobody anything.
		if from := mustString(valueOf(after, "moved_from", `null`)); from != "" {
			_, _, fromList, err := loadEntity(ctx, tx, merge.TypeTask, from)
			if err != nil {
				return err
			}
			if fromList != "" {
				_, err := listRole(ctx, tx, fromList, userID)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return err
				}
				if err == nil {
					old, _ := json.Marshal(fromList)
					rec.field, rec.old = "moved", old
				}
			}
		}
		recs = []historyRecord{rec}
	} else {
		recs = historyOf(before, after, c)
	}
	for _, r := range recs {
		made := historyMade(r.stamp, now)
		if joinedFields[r.field] {
			joined, err := joinHistory(ctx, tx, after.ID, userID, r, made)
			if err != nil {
				return err
			}
			if joined {
				continue
			}
		}
		var old any
		if r.old != nil {
			old = []byte(r.old)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO task_history(list_id,task_id,user_id,field,old_value,new_value,made_at,received_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			listID, after.ID, userID, r.field, old, []byte(r.new), made, now); err != nil {
			return err
		}
	}
	return nil
}

// joinHistory folds an edit into the last one to the same field, if the same person made that one moments ago. An
// edit that puts back what was there before leaves no entry at all.
func joinHistory(ctx context.Context, tx *sql.Tx, taskID, userID string, r historyRecord, made time.Time) (bool, error) {
	var id int64
	var by sql.NullString
	var first, last []byte
	var at time.Time
	err := tx.QueryRowContext(ctx, `
SELECT id, user_id, old_value, new_value, made_at FROM task_history WHERE task_id=$1 AND field=$2
ORDER BY made_at DESC, id DESC LIMIT 1`, taskID, r.field).Scan(&id, &by, &first, &last, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if by.String != userID || made.Sub(at).Abs() > historyJoin || !sameJSON(last, r.old) {
		return false, nil
	}
	if sameJSON(first, r.new) {
		_, err = tx.ExecContext(ctx, `DELETE FROM task_history WHERE id=$1`, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE task_history SET new_value=$2, made_at=$3 WHERE id=$1`, id, []byte(r.new), made)
	}
	return true, err
}

// HistoryEntry is one change to a task, or to something under it (Sub is then its title). UserID and Name are empty
// for a person who is no longer known.
type HistoryEntry struct {
	ID     int64           `json:"id"`
	UserID string          `json:"userId,omitempty"`
	Name   string          `json:"name,omitempty"`
	Field  string          `json:"field"`
	Old    json.RawMessage `json:"old,omitempty"`
	New    json.RawMessage `json:"new,omitempty"`
	Sub    string          `json:"sub,omitempty"`
	// Where a move was from and to; either is left out when the reader cannot see that list.
	From *HistoryPlace `json:"from,omitempty"`
	To   *HistoryPlace `json:"to,omitempty"`
	At   time.Time     `json:"at"`
}

// HistoryPlace is a list, and the task something sat under there ("" for directly in the list).
type HistoryPlace struct {
	List  string `json:"list"`
	Under string `json:"under,omitempty"`
}

// HistoryResult is a page of a task's history, newest first. People names the users that assignee values refer to.
// Next is the cursor for the older entries, empty when there are none.
type HistoryResult struct {
	Entries []HistoryEntry    `json:"entries"`
	People  map[string]string `json:"people"`
	Next    string            `json:"next,omitempty"`
}

// historyCursor reads "made-at-microseconds.id", the position of the last entry of a page.
func historyCursor(before string) (time.Time, int64, error) {
	a, b, ok := strings.Cut(before, ".")
	us, err1 := strconv.ParseInt(a, 10, 64)
	id, err2 := strconv.ParseInt(b, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return time.Time{}, 0, fmt.Errorf("%w: bad cursor", ErrBadRequest)
	}
	return time.UnixMicro(us), id, nil
}

// historyTask is what history needs to know of a task: all of it but the title is fixed when the task is made.
type historyTask struct {
	list, parent, title, from string
}

func (s *Store) historyTasks(ctx context.Context, into map[string]historyTask, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		var t historyTask
		if err := rows.Scan(&id, &t.list, &t.parent, &t.title, &t.from); err != nil {
			return nil, err
		}
		into[id] = t
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const historyTaskColumns = `e.id::text, e.list_id::text, COALESCE(e.fields->'parent_id'->>'value',''),
  COALESCE(e.fields->'title'->>'value',''), COALESCE(e.fields->'moved_from'->>'value','')`

// sameMove is how close together the two halves of a move are: the copy being made and the original deleted.
const sameMove = 10 * time.Second

// sameTick is how close to a tick of a repeating task the unticking of what is under it comes.
const sameTick = 2 * time.Second

// History returns what happened to a task and to everything under it, for anyone who can see its list. A task that
// was moved carries on the history of the one it came from, but only as far back as this person can see the lists it
// was in.
func (s *Store) History(ctx context.Context, userID, taskID, before string) (HistoryResult, error) {
	out := HistoryResult{Entries: []HistoryEntry{}, People: map[string]string{}}
	var cutAt time.Time
	var cutID int64
	if before != "" {
		var err error
		if cutAt, cutID, err = historyCursor(before); err != nil {
			return out, err
		}
	}

	visible := map[string]bool{}
	canSee := func(listID string) (bool, error) {
		if v, ok := visible[listID]; ok {
			return v, nil
		}
		_, err := listRole(ctx, s.db, listID, userID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		visible[listID] = err == nil
		return err == nil, nil
	}

	info := map[string]historyTask{}
	var chain []string // this one, then the ones it was moved from
	isChain := map[string]bool{}
	for id := taskID; id != "" && !isChain[id] && len(chain) <= historyMoves; {
		found, err := s.historyTasks(ctx, info, `SELECT `+historyTaskColumns+` FROM entities e WHERE e.type='task' AND e.id=$1`, id)
		if err != nil {
			return out, err
		}
		if len(found) == 0 {
			break
		}
		ok, err := canSee(info[id].list)
		if err != nil {
			return out, err
		}
		if !ok {
			break
		}
		isChain[id] = true
		chain = append(chain, id)
		id = info[id].from
	}
	if len(chain) == 0 {
		return out, ErrNotFound // the same answer for a task that is not there and one that is not theirs to see
	}

	// Everything under any of them. A task's parent is in its own list and never changes.
	var lists []string
	for _, id := range chain {
		lists = append(lists, info[id].list)
	}
	under, err := s.historyTasks(ctx, info, `
WITH RECURSIVE tree(id) AS (
  SELECT id FROM entities WHERE type='task' AND id = ANY($1::uuid[])
  UNION
  SELECT c.id FROM entities c JOIN tree ON c.fields->'parent_id'->>'value' = tree.id::text
  WHERE c.type='task' AND c.list_id = ANY($2::uuid[])
)
SELECT `+historyTaskColumns+` FROM tree JOIN entities e ON e.type='task' AND e.id = tree.id`, pq.Array(chain), pq.Array(lists))
	if err != nil {
		return out, err
	}
	inTree := map[string]bool{}
	for _, id := range under {
		inTree[id] = true
	}

	// The moves away from any of these: what each became, and when.
	type move struct {
		to string
		at time.Time
	}
	moves := map[string][]move{}
	rows, err := s.db.QueryContext(ctx, `
SELECT e.fields->'moved_from'->>'value', e.id::text, h.made_at FROM entities e
JOIN task_history h ON h.task_id = e.id AND h.field = 'moved'
WHERE e.type='task' AND e.fields->'moved_from'->>'value' = ANY($1)`, pq.Array(under))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var targets []string
	for rows.Next() {
		var from string
		var m move
		if err := rows.Scan(&from, &m.to, &m.at); err != nil {
			return out, err
		}
		moves[from] = append(moves[from], m)
		targets = append(targets, m.to)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	// And what they sat under, came from or went to, to say where.
	var others []string
	for _, id := range append(append([]string{}, under...), targets...) {
		for _, k := range []string{id, info[id].from, info[id].parent} {
			if k != "" {
				others = append(others, k)
			}
		}
	}
	for _, id := range chain {
		others = append(others, info[id].from, info[id].parent)
	}
	load := func(ids []string) error {
		_, err := s.historyTasks(ctx, info, `SELECT `+historyTaskColumns+` FROM entities e WHERE e.type='task' AND e.id::text = ANY($1)`, pq.Array(ids))
		return err
	}
	if err := load(others); err != nil {
		return out, err
	}
	var parents []string // of the ones just loaded
	for _, t := range info {
		if _, known := info[t.parent]; !known && t.parent != "" {
			parents = append(parents, t.parent)
		}
	}
	if err := load(parents); err != nil {
		return out, err
	}
	place := func(id string) (*HistoryPlace, error) {
		t, ok := info[id]
		if !ok {
			return nil, nil
		}
		see, err := canSee(t.list)
		if err != nil || !see {
			return nil, err
		}
		return &HistoryPlace{List: t.list, Under: info[t.parent].title}, nil
	}

	// Of what is under the task, only that it came, went or was ticked; and nobody's reminders but the reader's own,
	// on the task itself.
	all := append(append([]string{}, chain...), under...)
	hr, err := s.db.QueryContext(ctx, `
SELECT h.id, h.task_id::text, h.user_id, u.display_name, h.field, h.old_value, h.new_value, h.made_at
FROM task_history h LEFT JOIN users u ON u.id = h.user_id
WHERE h.task_id = ANY($1::uuid[]) AND (h.private_to IS NULL OR h.private_to = $2)
  AND (h.task_id = ANY($3::uuid[]) OR h.field IN ('created','completed','ticked','deleted','moved'))
ORDER BY h.made_at DESC, h.id DESC`, pq.Array(all), userID, pq.Array(chain))
	if err != nil {
		return out, err
	}
	defer hr.Close()
	type record struct {
		HistoryEntry
		task string
	}
	var records []record
	ticks := map[string][]HistoryEntry{} // of each repeating task
	for hr.Next() {
		var r record
		var by, name sql.NullString
		var old, now []byte
		if err := hr.Scan(&r.ID, &r.task, &by, &name, &r.Field, &old, &now, &r.At); err != nil {
			return out, err
		}
		r.UserID, r.Name, r.Old, r.New = by.String, name.String, old, now
		records = append(records, r)
		if r.Field == "ticked" {
			ticks[r.task] = append(ticks[r.task], r.HistoryEntry)
		}
	}
	if err := hr.Err(); err != nil {
		return out, err
	}
	// A repeating task unticks what is under it ready for next time. Nobody reopened those.
	readied := func(r record) bool {
		if r.Field != "completed" || !sameJSON(r.New, json.RawMessage(`false`)) {
			return false
		}
		for up := info[r.task].parent; up != ""; up = info[up].parent {
			for _, t := range ticks[up] {
				if t.UserID == r.UserID && t.At.Sub(r.At).Abs() <= sameTick {
					return true
				}
			}
		}
		return false
	}

	var people []string
	for _, r := range records {
		e, task := r.HistoryEntry, r.task
		if before != "" && (e.At.After(cutAt) || (e.At.Equal(cutAt) && e.ID >= cutID)) {
			continue // already sent
		}
		if readied(r) {
			continue
		}
		if !isChain[task] {
			e.Sub = info[task].title
		}

		// A move deletes the original. That is not a deletion the person made.
		if e.Field == "deleted" && sameJSON(e.New, json.RawMessage(`true`)) {
			to, carried := "", false
			for _, m := range moves[task] {
				if m.at.Sub(e.At).Abs() <= sameMove {
					to, carried = m.to, carried || inTree[m.to] || isChain[m.to]
				}
			}
			switch {
			case carried:
				continue // still under this task, under its new id
			case to != "" && !isChain[task]:
				e.Field, e.Old, e.New = "moved_out", nil, nil
				// Where it left from, so the sentence does not depend on where the task itself is now.
				if e.From, err = place(task); err != nil {
					return out, err
				}
				if e.To, err = place(to); err != nil {
					return out, err
				}
			}
		}
		if e.Field == "moved" {
			from := info[task].from
			if up := info[from].parent; !isChain[task] && up != "" && info[info[task].parent].from == up {
				continue // came along with its parent, which says so itself
			}
			e.Old, e.New = nil, nil
			if e.From, err = place(from); err != nil {
				return out, err
			}
			if e.To, err = place(task); err != nil {
				return out, err
			}
		}
		if len(out.Entries) == HistoryPage { // one more than fits: there is another page
			last := out.Entries[HistoryPage-1]
			out.Next = fmt.Sprintf("%d.%d", last.At.UnixMicro(), last.ID)
			break
		}
		if e.Field == "assignee" {
			for _, v := range []json.RawMessage{e.Old, e.New} {
				if id := mustString(v); id != "" {
					people = append(people, id)
				}
			}
		}
		out.Entries = append(out.Entries, e)
	}
	if len(people) > 0 {
		rs, err := s.db.QueryContext(ctx, `SELECT id::text, display_name FROM users WHERE id::text = ANY($1)`, pq.Array(people))
		if err != nil {
			return out, err
		}
		defer rs.Close()
		for rs.Next() {
			var id, name string
			if err := rs.Scan(&id, &name); err != nil {
				return out, err
			}
			out.People[id] = name
		}
		if err := rs.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// PurgeHistory removes what is older than HistoryKeep. Returns how many entries went.
func (s *Store) PurgeHistory(ctx context.Context) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM task_history WHERE received_at < $1`, s.now().Add(-HistoryKeep))
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// eraseHistory removes the history of tasks being emptied from the Trash, and of the ones they were moved from: it
// quotes the same titles and notes. A task moved from that is in use again (the move was undone) keeps its own.
func eraseHistory(ctx context.Context, tx *sql.Tx, ids []string) error {
	_, err := tx.ExecContext(ctx, `
WITH RECURSIVE chain(id) AS (
  SELECT unnest($1::uuid[])
  UNION
  SELECT old.id FROM chain
  JOIN entities e ON e.type='task' AND e.id = chain.id
  JOIN entities old ON old.type='task' AND old.id::text = e.fields->'moved_from'->>'value'
   AND COALESCE((old.fields->'deleted'->>'value')::boolean, false)
)
DELETE FROM task_history WHERE task_id IN (SELECT id FROM chain)`, pq.Array(ids))
	return err
}
