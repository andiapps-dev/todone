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
		for _, k := range []string{"repeat", "repeat_every", "repeat_days"} {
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

// HistoryEntry is one change to a task. UserID and Name are empty for a person who is no longer known.
type HistoryEntry struct {
	ID     int64           `json:"id"`
	UserID string          `json:"userId,omitempty"`
	Name   string          `json:"name,omitempty"`
	Field  string          `json:"field"`
	Old    json.RawMessage `json:"old,omitempty"`
	New    json.RawMessage `json:"new,omitempty"`
	At     time.Time       `json:"at"`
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

// History returns what happened to a task, for anyone who can see its list. A task that was moved carries on the
// history of the one it came from, but only as far back as this person can see the lists it was in.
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

	var tasks []string // this one, then the ones it was moved from
	seen := map[string]bool{}
	for id := taskID; id != "" && !seen[id] && len(tasks) <= historyMoves; {
		var listID string
		var from sql.NullString
		err := s.db.QueryRowContext(ctx, `SELECT list_id, fields->'moved_from'->>'value' FROM entities WHERE type='task' AND id=$1`, id).Scan(&listID, &from)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return out, err
		}
		ok, err := canSee(listID)
		if err != nil {
			return out, err
		}
		if !ok {
			break
		}
		seen[id] = true
		tasks = append(tasks, id)
		id = from.String
	}
	if len(tasks) == 0 {
		return out, ErrNotFound // the same answer for a task that is not there and one that is not theirs to see
	}

	// The tasks moved from were deleted by the move itself, which is not a deletion the person made: each one's last
	// is left out.
	q := `
SELECT h.id, h.user_id, u.display_name, h.field, h.old_value, h.new_value, h.made_at
FROM task_history h LEFT JOIN users u ON u.id = h.user_id
WHERE h.task_id = ANY($1::uuid[])
  AND h.id NOT IN (SELECT max(id) FROM task_history WHERE task_id = ANY($2::uuid[]) AND field='deleted' AND new_value='true'::jsonb GROUP BY task_id)`
	args := []any{pq.Array(tasks), pq.Array(tasks[1:])}
	if before != "" {
		q += ` AND (h.made_at, h.id) < ($3, $4)`
		args = append(args, cutAt, cutID)
	}
	rows, err := s.db.QueryContext(ctx, q+fmt.Sprintf(` ORDER BY h.made_at DESC, h.id DESC LIMIT %d`, HistoryPage+1), args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e HistoryEntry
		var by, name sql.NullString
		var old, now []byte
		if err := rows.Scan(&e.ID, &by, &name, &e.Field, &old, &now, &e.At); err != nil {
			return out, err
		}
		e.UserID, e.Name, e.Old, e.New = by.String, name.String, old, now
		out.Entries = append(out.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(out.Entries) > HistoryPage {
		out.Entries = out.Entries[:HistoryPage]
		last := out.Entries[HistoryPage-1]
		out.Next = fmt.Sprintf("%d.%d", last.At.UnixMicro(), last.ID)
	}

	var people []string
	for i := range out.Entries {
		e := &out.Entries[i]
		switch e.Field {
		case "moved": // where it came from is told only to someone who can see that list
			ok, err := canSee(mustString(e.Old))
			if err != nil {
				return out, err
			}
			if !ok {
				e.Old = nil
			}
		case "assignee":
			for _, v := range []json.RawMessage{e.Old, e.New} {
				if id := mustString(v); id != "" {
					people = append(people, id)
				}
			}
		}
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
