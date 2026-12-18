package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"todone-web-api/internal/merge"
)

// More of the public API's view of the data: tasks across lists, the Trash, categories, and the ledger behind the
// Idempotency-Key header. Everything here goes through the same checks as restapi.go (APIList, taskAnywhere, Push).

// ErrConflict is a request that cannot be done in the state things are in (restoring a task whose list is in the Trash).
var ErrConflict = errors.New("conflict")

// ---- tasks across lists ----

func allCursor(listID string, t RTask) string {
	return base64.RawURLEncoding.EncodeToString([]byte(listID + "\x00" + t.Position + "\x00" + t.ID))
}

func parseAllCursor(c string) (list, pos, id string, err error) {
	b, e := base64.RawURLEncoding.DecodeString(c)
	parts := strings.Split(string(b), "\x00")
	if e != nil || len(parts) != 3 {
		return "", "", "", fmt.Errorf("%w: that cursor is not one this API gave", ErrBadRequest)
	}
	return parts[0], parts[1], parts[2], nil
}

// APITasksAll is a page of the tasks in every list the person can reach, in list-id then position order (a stable order,
// so paging never skips or repeats), narrowed by the filter.
func (s *Store) APITasksAll(ctx context.Context, userID string, f TaskFilter, cursor string, limit int) ([]RTask, string, error) {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, MaxPage)
	lists, err := s.APILists(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	sort.Slice(lists, func(i, j int) bool { return lists[i].ID < lists[j].ID })
	var afterList, afterPos, afterID string
	if cursor != "" {
		if afterList, afterPos, afterID, err = parseAllCursor(cursor); err != nil {
			return nil, "", err
		}
	}
	out := []RTask{}
	for _, l := range lists {
		if cursor != "" && l.ID < afterList {
			continue
		}
		all, err := s.listEntities(ctx, l.ID, merge.TypeTask)
		if err != nil {
			return nil, "", err
		}
		sort.Slice(all, func(i, j int) bool {
			if all[i].Position != all[j].Position {
				return all[i].Position < all[j].Position
			}
			return all[i].ID < all[j].ID
		})
		for _, t := range all {
			if t.Deleted || !f.keep(t) {
				continue
			}
			if cursor != "" && l.ID == afterList && (t.Position < afterPos || (t.Position == afterPos && t.ID <= afterID)) {
				continue
			}
			if len(out) == limit {
				last := out[len(out)-1]
				return out, allCursor(last.ListID, last), nil
			}
			out = append(out, t)
		}
	}
	return out, "", nil
}

// ---- the Trash ----

// Trash is what the person deleted and can still bring back: lists, and tasks from lists that are not themselves in the
// Trash. What was deleted more than TrashDays ago has lost its content (see PurgeTrash) and is not listed.
type Trash struct {
	Lists []RList `json:"lists"`
	Tasks []RTask `json:"tasks"`
}

func (t RTask) trashed() bool {
	var b bool
	fieldAs(t.fields, "trashed", &b)
	return t.Deleted && b && t.Title != ""
}

// APITrash lists what can be restored.
func (s *Store) APITrash(ctx context.Context, userID string) (Trash, error) {
	out := Trash{Lists: []RList{}, Tasks: []RTask{}}
	lists, err := s.apiLists(ctx, userID, true)
	if err != nil {
		return out, err
	}
	for _, l := range lists {
		if l.Deleted {
			if l.trashed && l.Name != "" {
				out.Lists = append(out.Lists, l)
			}
			continue
		}
		ts, err := s.listEntities(ctx, l.ID, merge.TypeTask)
		if err != nil {
			return out, err
		}
		for _, t := range ts {
			if t.trashed() {
				out.Tasks = append(out.Tasks, t)
			}
		}
	}
	sort.Slice(out.Tasks, func(i, j int) bool { return out.Tasks[i].ID < out.Tasks[j].ID })
	return out, nil
}

// APIRestoreTask brings a task back from the Trash (just that task, as the app does: a subtask deleted on its own is restored on its own). A task that is not in the
// Trash comes back unchanged (so a repeat is harmless); one whose list is in the Trash, or that has been emptied, cannot.
func (s *Store) APIRestoreTask(ctx context.Context, userID, taskID string) (RTask, error) {
	t, err := s.taskAnywhere(ctx, userID, taskID)
	if err != nil {
		return RTask{}, err
	}
	if !t.Deleted {
		return t, nil
	}
	if !t.trashed() {
		return RTask{}, ErrNotFound // deleted for good (emptied from the Trash)
	}
	if _, err := s.APIList(ctx, userID, t.ListID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return RTask{}, fmt.Errorf("%w: its list is in the Trash; restore the list first", ErrConflict)
		}
		return RTask{}, err
	}
	// Only this task, as the app's Trash does: a subtask that was deleted on its own stays in the Trash until it is restored itself.
	back := map[string]json.RawMessage{"deleted": json.RawMessage("false"), "trashed": json.RawMessage("false")}
	if err := s.serverEdit(ctx, userID, merge.TypeTask, taskID, back); err != nil {
		return RTask{}, err
	}
	return s.APITask(ctx, userID, taskID)
}

// APIRestoreList brings a list back from the Trash (only its owner may).
func (s *Store) APIRestoreList(ctx context.Context, userID, listID string) (RList, error) {
	if !merge.ValidID(listID) {
		return RList{}, ErrNotFound
	}
	lists, err := s.apiLists(ctx, userID, true)
	if err != nil {
		return RList{}, err
	}
	for _, l := range lists {
		if l.ID != listID {
			continue
		}
		if !l.Deleted {
			return l, nil
		}
		if !l.trashed || l.Name == "" {
			return RList{}, ErrNotFound
		}
		if err := s.serverEdit(ctx, userID, merge.TypeList, listID, map[string]json.RawMessage{"deleted": json.RawMessage("false"), "trashed": json.RawMessage("false")}); err != nil {
			return RList{}, err
		}
		return s.APIList(ctx, userID, listID)
	}
	return RList{}, ErrNotFound
}

// ---- categories ----

// APICategory is one live category the person can see.
func (s *Store) APICategory(ctx context.Context, userID, catID string) (RCategory, error) {
	if !merge.ValidID(catID) {
		return RCategory{}, ErrNotFound
	}
	var listID string
	err := s.db.QueryRowContext(ctx, `SELECT list_id::text FROM entities WHERE type='category' AND id=$1`, catID).Scan(&listID)
	if errors.Is(err, sql.ErrNoRows) {
		return RCategory{}, ErrNotFound
	}
	if err != nil {
		return RCategory{}, err
	}
	cats, err := s.APICategories(ctx, userID, listID)
	if err != nil {
		return RCategory{}, err
	}
	for _, c := range cats {
		if c.ID == catID {
			return c, nil
		}
	}
	return RCategory{}, ErrNotFound
}

// APICreateCategory adds a category at the end of a list's; the same id twice is the same category. Who may is the
// sync's rule (the owner and editors).
func (s *Store) APICreateCategory(ctx context.Context, userID, listID, id string, fields map[string]json.RawMessage) (RCategory, bool, error) {
	cats, err := s.APICategories(ctx, userID, listID)
	if err != nil {
		return RCategory{}, false, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	if !merge.ValidID(id) {
		return RCategory{}, false, bad("bad id")
	}
	for _, c := range cats {
		if c.ID == id {
			return c, true, nil
		}
	}
	last := ""
	if len(cats) > 0 {
		last = cats[len(cats)-1].Position
	}
	pos, err := fracBetween(last, "")
	if err != nil {
		return RCategory{}, false, err
	}
	f := map[string]merge.FieldState{"list_id": s.serverField(jsonString(listID)), "position": s.serverField(jsonString(pos))}
	for k, v := range fields {
		f[k] = s.serverField(v)
	}
	if err := s.serverWrite(ctx, userID, []merge.Change{{Type: merge.TypeCategory, ID: id, Fields: f}}); err != nil {
		return RCategory{}, false, err
	}
	c, err := s.APICategory(ctx, userID, id)
	return c, false, err
}

// APIPatchCategory changes a category's name or colour.
func (s *Store) APIPatchCategory(ctx context.Context, userID, catID string, patch map[string]json.RawMessage) (RCategory, error) {
	if _, err := s.APICategory(ctx, userID, catID); err != nil {
		return RCategory{}, err
	}
	if len(patch) > 0 {
		if err := s.serverEdit(ctx, userID, merge.TypeCategory, catID, patch); err != nil {
			return RCategory{}, err
		}
	}
	return s.APICategory(ctx, userID, catID)
}

// APIDeleteCategory removes a category. Its tasks keep pointing at it and simply show no category, as in the app.
func (s *Store) APIDeleteCategory(ctx context.Context, userID, catID string) error {
	if _, err := s.APICategory(ctx, userID, catID); err != nil {
		return err
	}
	return s.serverEdit(ctx, userID, merge.TypeCategory, catID, map[string]json.RawMessage{"deleted": json.RawMessage("true")})
}

// ---- the Idempotency-Key ledger ----

// IdempotencyHold is how long a key's request is remembered.
const IdempotencyHold = 24 // hours

func bodyHash(parts ...string) []byte {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s;", len(p), p)
	}
	return h.Sum(nil)
}

// RequestHash fingerprints a request so the same Idempotency-Key with a different one can be told apart.
func RequestHash(parts ...string) []byte { return bodyHash(parts...) }

// IdempotencyCheck says whether this key was used in the last day for this route, and if so whether the request is the
// same one.
func (s *Store) IdempotencyCheck(ctx context.Context, userID, route, key string, hash []byte) (seen, same bool, err error) {
	var stored []byte
	err = s.db.QueryRowContext(ctx, `
SELECT body_hash FROM idempotency_keys WHERE user_id=$1 AND route=$2 AND key=$3 AND created_at > $4`,
		userID, route, key, s.now().Add(-IdempotencyHold*time.Hour)).Scan(&stored)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, false, nil
		}
		return false, false, err
	}
	return true, string(stored) == string(hash), nil
}

// IdempotencyRecord remembers what was asked under a key, and forgets what is a day old.
func (s *Store) IdempotencyRecord(ctx context.Context, userID, route, key string, hash []byte) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE user_id=$1 AND created_at <= $2`, userID, s.now().Add(-IdempotencyHold*time.Hour)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO idempotency_keys(user_id, route, key, body_hash, created_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
		userID, route, key, hash, s.now())
	return err
}
