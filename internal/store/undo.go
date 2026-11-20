package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// UndoSay removes what the sentence with this id added (its items, and the review task if there was one), for
// someone who heard it wrong. The ids are derived from the sentence id, so nothing needs to be remembered.
// The tasks are deleted like any deletion (they can be restored from the app's Undo/trash like any other), and
// only by someone who may edit the list. It returns how many tasks it removed; ErrNotFound if the sentence
// added nothing that is still there.
func (s *Store) UndoSay(ctx context.Context, userID, sayID string) (int, error) {
	if !merge.ValidID(sayID) {
		return 0, fmt.Errorf("%w: id must be a lower-case UUID", ErrBadRequest)
	}
	labels := make([]string, 0, 21)
	for i := 0; i < 20; i++ {
		labels = append(labels, fmt.Sprint(i))
	}
	labels = append(labels, "review")
	var ids []string
	for _, l := range labels {
		ids = append(ids, uuid.NewSHA1(sayNamespace, []byte(sayID+"#"+l)).String())
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id::text FROM entities
WHERE type='task' AND id::text = ANY($1)
  AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, ids)
	if err != nil {
		return 0, err
	}
	var live []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		live = append(live, id)
	}
	rows.Close()
	if len(live) == 0 {
		return 0, ErrNotFound
	}
	for _, id := range live {
		if err := s.serverEdit(ctx, userID, merge.TypeTask, id, map[string]json.RawMessage{"deleted": json.RawMessage("true")}); err != nil {
			return 0, err
		}
	}
	return len(live), nil
}
