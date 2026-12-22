package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/lib/pq"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
)

// TrashDays is how long something a person deleted stays in the Trash, where it can be brought back.
const TrashDays = 30

// PurgeTrash makes what was deleted more than TrashDays ago really go: a task or list the app put in the Trash
// (deleted and trashed) loses its content (title, notes, link and the rest, and any conflict that quoted them).
//
// The row itself stays as a stub with its deleted and trashed marks, its list and its parent. Taking the row away
// would let a phone that was offline for a month, still holding the old task, send it back as if new; the stub keeps
// the delete in force. Every changed row moves on to a new list version so devices pull the stub and can drop the
// content they hold. Returns how many tasks and lists were emptied.
func (s *Store) PurgeTrash(ctx context.Context) (int, error) {
	cutoff := s.now().Add(-TrashDays * 24 * time.Hour)
	// Candidates: marked deleted and trashed, and not already emptied (a task keeps its title until then).
	lists, err := queryStrings(ctx, s.db, `
SELECT DISTINCT list_id FROM entities
WHERE type IN ('task','list')
  AND fields->'deleted'->'value' = 'true'::jsonb AND fields->'trashed'->'value' = 'true'::jsonb
  AND (fields ? 'title' OR fields ? 'name')`)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, l := range lists {
		n, err := s.purgeList(ctx, l, cutoff)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// expired reports whether a field was written before the cutoff: by its stamp,
// and, where the server noted when it received it, by that too (a device with a
// slow clock must not empty the Trash early).
func expired(f merge.FieldState, cutoff time.Time) bool {
	ms, _, _, err := hlc.Parse(f.Stamp)
	return err == nil && time.UnixMilli(max(ms, f.At)).Before(cutoff)
}

func isTrue(f merge.FieldState) bool {
	var b bool
	return json.Unmarshal(f.Value, &b) == nil && b
}

type trashEnt struct {
	typ, id string
	fields  map[string]merge.FieldState
}

func (s *Store) purgeList(ctx context.Context, listID string, cutoff time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var version int64
	if err := tx.QueryRowContext(ctx, `SELECT version FROM lists WHERE id=$1 FOR UPDATE`, listID).Scan(&version); err != nil {
		return 0, nil // the list is gone already
	}
	rs, err := tx.QueryContext(ctx, `SELECT type, id, fields FROM entities WHERE list_id=$1 AND type IN ('task','list','reminder','category','attachment')`, listID)
	if err != nil {
		return 0, err
	}
	var all []trashEnt
	for rs.Next() {
		var e trashEnt
		var raw []byte
		if err := rs.Scan(&e.typ, &e.id, &raw); err != nil {
			rs.Close()
			return 0, err
		}
		if err := json.Unmarshal(raw, &e.fields); err != nil {
			rs.Close()
			return 0, err
		}
		all = append(all, e)
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return 0, err
	}

	trashedLongAgo := func(e trashEnt) bool {
		return isTrue(e.fields["deleted"]) && isTrue(e.fields["trashed"]) && expired(e.fields["deleted"], cutoff)
	}
	// A list that has been in the Trash long enough takes all of its tasks with it.
	listGone := false
	for _, e := range all {
		if e.typ == merge.TypeList && trashedLongAgo(e) {
			listGone = true
		}
	}
	gone := map[string]bool{}
	for _, e := range all {
		switch e.typ {
		case merge.TypeList:
			if listGone && e.fields["name"].Stamp != "" {
				gone[e.typ+"/"+e.id] = true
			}
		case merge.TypeCategory:
			// Its name is content, so it goes with the list (a category on its own is only ever hidden, not Trashed).
			if listGone && e.fields["name"].Stamp != "" {
				gone[e.typ+"/"+e.id] = true
			}
		case merge.TypeTask:
			if e.fields["title"].Stamp == "" {
				continue // already a stub
			}
			if listGone || trashedLongAgo(e) {
				gone[e.typ+"/"+e.id] = true
			}
		}
	}
	// Reminders on a task that is going go with it.
	for _, e := range all {
		if e.typ != merge.TypeReminder {
			continue
		}
		var tid string
		_ = json.Unmarshal(e.fields["task_id"].Value, &tid)
		if gone[merge.TypeTask+"/"+tid] && e.fields["remind_at"].Stamp != "" {
			gone[e.typ+"/"+e.id] = true
		}
	}
	// So do a task's attachments: their rows are emptied here and the files are swept (SweepAttachments).
	for _, e := range all {
		if e.typ != merge.TypeAttachment || e.fields["sha256"].Stamp == "" {
			continue
		}
		var tid string
		_ = json.Unmarshal(e.fields["task_id"].Value, &tid)
		if listGone || gone[merge.TypeTask+"/"+tid] {
			gone[e.typ+"/"+e.id] = true
		}
	}
	if len(gone) == 0 {
		return 0, nil
	}

	var tasksGone []string
	for _, e := range all {
		if e.typ == merge.TypeTask && gone[e.typ+"/"+e.id] {
			tasksGone = append(tasksGone, e.id)
		}
	}
	if err := eraseHistory(ctx, tx, tasksGone); err != nil {
		return 0, err
	}

	newVersion := version + 1
	stamp := s.srv.Now()
	count := 0
	var ids []string
	for _, e := range all {
		if !gone[e.typ+"/"+e.id] {
			continue
		}
		keep := map[string]merge.FieldState{}
		for _, k := range []string{"deleted", "trashed", "list_id", "parent_id", "task_id"} {
			if f, ok := e.fields[k]; ok {
				keep[k] = f
			}
		}
		if !isTrue(keep["deleted"]) { // emptied because its list was: it is deleted from now on
			keep["deleted"] = merge.FieldState{Value: json.RawMessage("true"), Stamp: stamp}
		}
		raw, err := json.Marshal(keep)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE entities SET fields=$3, rev=$4 WHERE type=$1 AND id=$2`, e.typ, e.id, raw, newVersion); err != nil {
			return 0, err
		}
		ids = append(ids, e.id)
		if e.typ != merge.TypeReminder && e.typ != merge.TypeAttachment {
			count++
		}
	}
	// What was said about them in a conflict is content too.
	if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE entity_id = ANY($1::uuid[])`, pq.Array(ids)); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE lists SET version=$2 WHERE id=$1`, listID, newVersion); err != nil {
		return 0, err
	}
	return count, tx.Commit()
}
