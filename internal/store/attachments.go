package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"todone-web-api/internal/attach"
	"todone-web-api/internal/merge"
)

// AttachmentSettings is what a server needs to keep files on tasks. With no Blobs, attachments are switched off: the
// app does not offer them and a row for one is refused.
type AttachmentSettings struct {
	Blobs      *attach.Store
	MaxBytes   int64 // the largest file
	MaxPerTask int   // how many a task can have
}

// SetAttachments sets where files are kept and the limits on them (see AttachmentSettings).
func (s *Store) SetAttachments(a AttachmentSettings) { s.attach = a }

// Attachments reports the settings in force.
func (s *Store) Attachments() AttachmentSettings { return s.attach }

// AttachmentInfo is what a download needs to know about an attachment.
type AttachmentInfo struct {
	ID       string
	ListID   string
	TaskID   string
	SHA256   string
	Name     string
	Mime     string
	Size     int64
	HasThumb bool
	Rotation int
}

// AttachmentFor finds the live attachment id in list listID for someone who can see that list, or ErrNotFound (also
// when it is deleted, belongs to a task that is, or the person is not on the list: they are not told which).
func (s *Store) AttachmentFor(ctx context.Context, userID, listID, id string) (AttachmentInfo, error) {
	if _, err := listRole(ctx, s.db, listID, userID); err != nil {
		return AttachmentInfo{}, err
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='attachment' AND id=$1 AND list_id=$2`, id, listID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return AttachmentInfo{}, ErrNotFound
	}
	if err != nil {
		return AttachmentInfo{}, err
	}
	var f map[string]merge.FieldState
	if err := json.Unmarshal(raw, &f); err != nil {
		return AttachmentInfo{}, err
	}
	if isTrue(f["deleted"]) || f["sha256"].Stamp == "" { // deleted, or emptied from the Trash
		return AttachmentInfo{}, ErrNotFound
	}
	info := AttachmentInfo{ID: id, ListID: listID, SHA256: fieldText(f["sha256"]), Name: fieldText(f["name"]), Mime: fieldText(f["mime"]), TaskID: fieldText(f["task_id"]), HasThumb: isTrue(f["has_thumb"])}
	_ = json.Unmarshal(f["size"].Value, &info.Size)
	_ = json.Unmarshal(f["rotation"].Value, &info.Rotation)
	// A task that is deleted keeps its attachments until the Trash lets go of it, but they are not shown meanwhile.
	var tf []byte
	if err := s.db.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='task' AND id=$1 AND list_id=$2`, info.TaskID, listID).Scan(&tf); err != nil {
		return AttachmentInfo{}, ErrNotFound
	}
	var task map[string]merge.FieldState
	if err := json.Unmarshal(tf, &task); err != nil {
		return AttachmentInfo{}, err
	}
	if isTrue(task["deleted"]) {
		return AttachmentInfo{}, ErrNotFound
	}
	return info, nil
}

// CanAttach reports whether the person may add files to tasks in the list: the owner, editors and helpers.
func (s *Store) CanAttach(ctx context.Context, userID, listID string) (bool, error) {
	role, err := listRole(ctx, s.db, listID, userID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return role != "viewer" && err == nil, err
}

func fieldText(f merge.FieldState) string {
	var v string
	_ = json.Unmarshal(f.Value, &v)
	return v
}

// attachmentRefusal is why a person may not make change c to the attachment (existing is nil when it is being created),
// or "". A viewer changes nothing. A helper adds files and turns any of them, but only takes away their own.
func attachmentRefusal(role, userID string, existing *merge.Row, c merge.Change) string {
	if role == "viewer" {
		return "this list is read-only for you"
	}
	if role == "helper" && existing != nil {
		_, deletes := c.Fields["deleted"]
		_, renames := c.Fields["name"]
		if (deletes || renames) && existing.Fields["sha256"].By != userID {
			return "a helper can only change attachments they added"
		}
	}
	return ""
}

// checkAttachmentCreate is the part of checkCreate for an attachment: it is for a live task of this list, the task has room for
// it, and the file (and its thumbnail) really is on this server at the size the row says.
func (s *Store) checkAttachmentCreate(ctx context.Context, tx *sql.Tx, userID, listID string, c merge.Change) (string, error) {
	if s.attach.Blobs == nil {
		return "attachments are not set up on this server", nil
	}
	// (the row's list is the one it was filed under: Push read it from the row itself)
	taskID, _ := fieldString(c, "task_id")
	var tf []byte
	err := tx.QueryRowContext(ctx, `SELECT fields FROM entities WHERE type='task' AND id=$1 AND list_id=$2`, taskID, listID).Scan(&tf)
	if errors.Is(err, sql.ErrNoRows) {
		return "task not found in this list", nil
	}
	if err != nil {
		return "", err
	}
	var fields map[string]merge.FieldState
	if err := json.Unmarshal(tf, &fields); err != nil {
		return "", err
	}
	if isTrue(fields["deleted"]) {
		return "that task is deleted", nil
	}
	if msg, err := s.attachmentRoom(ctx, tx, listID, taskID); msg != "" || err != nil {
		return msg, err
	}
	sha, _ := fieldString(c, "sha256")
	var size int64
	_ = json.Unmarshal(c.Fields["size"].Value, &size)
	have, err := s.attach.Blobs.Size(sha, false)
	if err != nil || have != size {
		return "the file has not been uploaded", nil
	}
	if f, ok := c.Fields["has_thumb"]; ok && isTrue(f) {
		if _, err := s.attach.Blobs.Size(sha, true); err != nil {
			return "the thumbnail has not been uploaded", nil
		}
	}
	if s.attach.MaxBytes > 0 && size > s.attach.MaxBytes {
		return "that file is too big", nil
	}
	// Having the file's hash is not having the file: the author must have sent the bytes, or share a list that has them
	// (moving or copying a task attaches the same file again).
	var ok bool
	if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM blob_uploads WHERE sha=$1 AND user_id=$2)
    OR EXISTS (SELECT 1 FROM entities e WHERE e.type='attachment' AND e.fields->'sha256'->>'value'=$1
               AND (EXISTS (SELECT 1 FROM lists l WHERE l.id=e.list_id AND l.owner_id=$2)
                 OR EXISTS (SELECT 1 FROM list_members m WHERE m.list_id=e.list_id AND m.user_id=$2)))`, sha, userID).Scan(&ok); err != nil {
		return "", err
	}
	if !ok {
		return "the file has not been uploaded", nil
	}
	return "", nil
}

// attachmentRoom is "" when the task has room for another file, else why not.
func (s *Store) attachmentRoom(ctx context.Context, tx *sql.Tx, listID, taskID string) (string, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM entities WHERE type='attachment' AND list_id=$1 AND fields->'task_id'->>'value'=$2
 AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, listID, taskID).Scan(&n); err != nil {
		return "", err
	}
	if s.attach.MaxPerTask > 0 && n >= s.attach.MaxPerTask {
		return fmt.Sprintf("a task can have at most %d attachments", s.attach.MaxPerTask), nil
	}
	return "", nil
}

// RecordBlobUpload notes that this person sent the bytes of the file with this hash.
func (s *Store) RecordBlobUpload(ctx context.Context, userID, sha string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO blob_uploads(sha,user_id) VALUES($1,$2) ON CONFLICT (sha,user_id) DO UPDATE SET at=now()`, sha, userID)
	return err
}

// SweepAttachments removes files that no attachment names any more: the file of one that was deleted (a day after, so an
// Undo still works), one emptied from the Trash, and an upload whose row never came. A file written in the last day is
// never touched, since its row may not have reached the server yet. It returns how many files and bytes went.
func (s *Store) SweepAttachments(ctx context.Context) (int, int64, error) {
	if s.attach.Blobs == nil {
		return 0, 0, nil
	}
	cutoff := s.now().Add(-24 * time.Hour)
	all, err := queryStrings(ctx, s.db, `SELECT fields::text FROM entities WHERE type='attachment'`)
	if err != nil {
		return 0, 0, err
	}
	keep := map[string]bool{}
	for _, raw := range all {
		var f map[string]merge.FieldState
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			continue
		}
		sha := fieldText(f["sha256"])
		if sha == "" || (isTrue(f["deleted"]) && expired(f["deleted"], cutoff)) {
			continue
		}
		keep[sha] = true
	}
	// who-sent-what for files nothing names any more goes with them
	if _, err := s.db.ExecContext(ctx, `DELETE FROM blob_uploads b WHERE b.at < $1
 AND NOT EXISTS (SELECT 1 FROM entities e WHERE e.type='attachment' AND e.fields->'sha256'->>'value'=b.sha)`, cutoff); err != nil {
		return 0, 0, err
	}
	return s.attach.Blobs.Sweep(keep, cutoff)
}
