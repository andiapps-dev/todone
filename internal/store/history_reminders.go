package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"todone-web-api/internal/merge"
)

// A reminder's part of its task's history. Only the person whose reminder it is sees it (task_history.private_to).

// unsaidKey marks writes the server makes on its own (a repeating reminder moving on to its next time, or being
// re-timed for a new time zone), which are not something anyone did.
type unsaidKey struct{}

func unsaid(ctx context.Context) context.Context { return context.WithValue(ctx, unsaidKey{}, true) }

// reminderOf is what a reminder asks for, or null if it asks for nothing (deleted, or never given a time).
func reminderOf(r *merge.Row) json.RawMessage {
	if r == nil || sameJSON(valueOf(r, "deleted", `false`), json.RawMessage(`true`)) {
		return json.RawMessage(`null`)
	}
	at, onDue := mustString(valueOf(r, "remind_at", `null`)), mustString(valueOf(r, "on_due", `""`))
	if at == "" && onDue == "" {
		return json.RawMessage(`null`)
	}
	b, _ := json.Marshal(map[string]json.RawMessage{
		"at": valueOf(r, "remind_at", `null`), "onDue": valueOf(r, "on_due", `""`),
		"repeat": valueOf(r, "repeat", `""`), "days": valueOf(r, "repeat_days", `[]`),
	})
	return b
}

// followsDueDate reports whether an "on the due day" reminder is at its own time of day (or has none, the task having
// no date): that is the date having moved. Any other time is one somebody chose, such as a snooze.
func followsDueDate(r *merge.Row) bool {
	at, err := time.Parse(time.RFC3339, mustString(valueOf(r, "remind_at", `null`)))
	if err != nil {
		return true
	}
	zone, err := time.LoadLocation(mustString(valueOf(r, "tz", `""`)))
	return err != nil || at.In(zone).Format("15:04") == mustString(valueOf(r, "on_due", `""`))
}

// recordReminder writes what a change did to a person's reminder, in the change's own transaction.
func (s *Store) recordReminder(ctx context.Context, tx *sql.Tx, userID, listID string, before, after *merge.Row, c merge.Change) error {
	if ctx.Value(unsaidKey{}) != nil {
		return nil
	}
	old, now := reminderOf(before), reminderOf(after)
	if sameJSON(old, now) {
		return nil // only acknowledged, or nothing that shows
	}
	// "On the due day" keeps its time in step with the task's date; the date's own entry says what happened.
	if before != nil {
		was, is := mustString(valueOf(before, "on_due", `""`)), mustString(valueOf(after, "on_due", `""`))
		if was != "" && was == is && sameJSON(valueOf(before, "deleted", `false`), valueOf(after, "deleted", `false`)) && followsDueDate(after) {
			return nil
		}
	}
	taskID := mustString(valueOf(after, "task_id", `null`))
	task, _, _, err := loadEntity(ctx, tx, merge.TypeTask, taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return nil
	}
	// Moving a task copies this person's reminders to the new one and removes the old; neither is theirs to read about.
	// The task is deleted by then (and on undoing a move, the copy is).
	if sameJSON(valueOf(task, "deleted", `false`), json.RawMessage(`true`)) {
		return nil
	}
	if from := mustString(valueOf(task, "moved_from", `null`)); from != "" && before == nil {
		var carried bool
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM entities WHERE type='reminder' AND owner_id=$1 AND fields->'task_id'->>'value' = $2
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false
  AND COALESCE(fields->'remind_at'->>'value','') = $3 AND COALESCE(fields->'on_due'->>'value','') = $4)`,
			userID, from, mustString(valueOf(after, "remind_at", `null`)), mustString(valueOf(after, "on_due", `""`))).Scan(&carried); err != nil {
			return err
		}
		if carried {
			return nil
		}
	}
	// Bringing back what was never said to be removed (undoing a move) is not news either. Setting a reminder again
	// writes its time, so it is told apart.
	_, hasTime := c.Fields["remind_at"]
	if before != nil && sameJSON(old, json.RawMessage(`null`)) && !hasTime {
		var removed bool
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM task_history WHERE task_id=$1 AND private_to=$2 AND field='reminder' AND new_value = 'null'::jsonb)`,
			taskID, userID).Scan(&removed); err != nil {
			return err
		}
		if !removed {
			return nil
		}
	}
	at := s.now()
	stamped := at
	for name := range c.Fields {
		if f, ok := after.Fields[name]; ok {
			stamped = historyMade(f.Stamp, at)
			break
		}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO task_history(list_id,task_id,user_id,field,old_value,new_value,made_at,received_at,private_to)
VALUES($1,$2,$3,'reminder',$4,$5,$6,$7,$3)`, listID, taskID, userID, []byte(old), []byte(now), stamped, at)
	return err
}

// recordAttachment writes a file being added to or taken off a task into the task's history: field "attachment", the
// file's name in new for an added (or put back) file and in old for a removed one. A rename, a turn and the sweep say
// nothing. Moving a task carries its files over as new rows and removes the old ones; that is the move, not news.
func (s *Store) recordAttachment(ctx context.Context, tx *sql.Tx, userID, listID string, before, after *merge.Row, c merge.Change) error {
	if ctx.Value(unsaidKey{}) != nil {
		return nil
	}
	gone := sameJSON(valueOf(after, "deleted", `false`), json.RawMessage(`true`))
	if before != nil && gone == sameJSON(valueOf(before, "deleted", `false`), json.RawMessage(`true`)) {
		return nil // nothing about being there changed
	}
	taskID := mustString(valueOf(after, "task_id", `null`))
	task, _, _, err := loadEntity(ctx, tx, merge.TypeTask, taskID)
	if err != nil {
		return err
	}
	if task == nil || sameJSON(valueOf(task, "deleted", `false`), json.RawMessage(`true`)) {
		return nil
	}
	if from := mustString(valueOf(task, "moved_from", `null`)); from != "" && before == nil {
		var carried bool
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM entities WHERE type='attachment' AND fields->'task_id'->>'value' = $1 AND fields->'sha256'->>'value' = $2)`,
			from, mustString(valueOf(after, "sha256", `""`))).Scan(&carried); err != nil {
			return err
		}
		if carried {
			return nil
		}
	}
	if gone {
		// the task has been moved on: its files were copied to the new one and these are the originals going
		var successor bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM entities WHERE type='task' AND fields->'moved_from'->>'value' = $1)`, taskID).Scan(&successor); err != nil {
			return err
		}
		if successor {
			return nil
		}
	}
	name, _ := json.Marshal(mustString(valueOf(after, "name", `""`)))
	var old, now any
	if gone {
		old = []byte(name)
	} else {
		now = []byte(name)
	}
	at := s.now()
	stamped := at
	for field := range c.Fields {
		if f, ok := after.Fields[field]; ok {
			stamped = historyMade(f.Stamp, at)
			break
		}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO task_history(list_id,task_id,user_id,field,old_value,new_value,made_at,received_at) VALUES($1,$2,$3,'attachment',$4,$5,$6,$7)`,
		listID, taskID, userID, old, now, stamped, at)
	return err
}
