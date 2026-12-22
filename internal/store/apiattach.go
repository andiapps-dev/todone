package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// The public API's view of attachments (files on tasks). The bytes are served by the api package; this is the rows.

// RAttachment is a file on a task as the public API shows it.
type RAttachment struct {
	ID       string `json:"id"`
	TaskID   string `json:"taskId"`
	Name     string `json:"name"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	Rotation int    `json:"rotation"`
	HasThumb bool   `json:"hasThumb"`
	AddedAt  string `json:"addedAt"`
	AddedBy  string `json:"addedBy"`
}

func rattachment(id, taskID string, f map[string]merge.FieldState) RAttachment {
	a := RAttachment{ID: id, TaskID: taskID, Name: fieldText(f["name"]), Mime: fieldText(f["mime"]), HasThumb: isTrue(f["has_thumb"]), AddedAt: fieldText(f["added_at"]), AddedBy: f["sha256"].By}
	_ = json.Unmarshal(f["size"].Value, &a.Size)
	_ = json.Unmarshal(f["rotation"].Value, &a.Rotation)
	return a
}

// APIAttachments are a task's live files, oldest first.
func (s *Store) APIAttachments(ctx context.Context, userID, taskID string) ([]RAttachment, error) {
	t, err := s.APITask(ctx, userID, taskID)
	if err != nil {
		return nil, err
	}
	rows, err := s.entityFields(ctx, `SELECT id, fields FROM entities WHERE type='attachment' AND list_id=$1 AND fields->'task_id'->>'value'=$2`, t.ListID, taskID)
	if err != nil {
		return nil, err
	}
	out := []RAttachment{}
	for _, e := range rows {
		if isTrue(e.fields["deleted"]) || e.fields["sha256"].Stamp == "" {
			continue
		}
		out = append(out, rattachment(e.id, taskID, e.fields))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AddedAt != out[j].AddedAt {
			return out[i].AddedAt < out[j].AddedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// APIAttachment finds a live file by id among the lists the person can see.
func (s *Store) APIAttachment(ctx context.Context, userID, id string) (AttachmentInfo, error) {
	if !merge.ValidID(id) {
		return AttachmentInfo{}, ErrNotFound
	}
	var listID string
	err := s.db.QueryRowContext(ctx, `SELECT list_id::text FROM entities WHERE type='attachment' AND id=$1`, id).Scan(&listID)
	if errors.Is(err, sql.ErrNoRows) {
		return AttachmentInfo{}, ErrNotFound
	}
	if err != nil {
		return AttachmentInfo{}, err
	}
	return s.AttachmentFor(ctx, userID, listID, id)
}

// APIAddAttachment attaches a file that is already kept (by its hash) to a task, as the person: the same checks as when the
// app does it (the role, the size, how many a task may have).
func (s *Store) APIAddAttachment(ctx context.Context, userID, taskID, sha string, size int64, mime, name, addedAt string, hasThumb bool) (RAttachment, error) {
	t, err := s.APITask(ctx, userID, taskID)
	if err != nil {
		return RAttachment{}, err
	}
	id := uuid.NewString()
	kv := map[string]json.RawMessage{
		"list_id": jsonString(t.ListID), "task_id": jsonString(taskID), "sha256": jsonString(sha), "mime": jsonString(mime),
		"added_at": jsonString(addedAt), "name": jsonString(name),
	}
	kv["size"], _ = json.Marshal(size)
	if hasThumb {
		kv["has_thumb"] = json.RawMessage("true")
	}
	f := map[string]merge.FieldState{}
	for k, v := range kv {
		f[k] = s.serverField(v)
	}
	if err := s.serverWrite(ctx, userID, []merge.Change{{Type: merge.TypeAttachment, ID: id, Fields: f}}); err != nil {
		return RAttachment{}, err
	}
	all, err := s.APIAttachments(ctx, userID, taskID)
	if err != nil {
		return RAttachment{}, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return RAttachment{}, ErrNotFound
}

// APIDeleteAttachment takes a file off its task (as the app's Remove does: the file itself goes at the next sweep).
func (s *Store) APIDeleteAttachment(ctx context.Context, userID, id string) error {
	if _, err := s.APIAttachment(ctx, userID, id); err != nil {
		return err
	}
	return s.serverEdit(ctx, userID, merge.TypeAttachment, id, map[string]json.RawMessage{"deleted": json.RawMessage("true")})
}
