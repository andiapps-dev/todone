package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"todone-web-api/internal/fracindex"
	"todone-web-api/internal/merge"
)

// CaptureTarget is a list a link can be saved to: one the person owns or may edit.
type CaptureTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"` // owner or editor
}

// CaptureTargets lists where the person can save things, by name.
func (s *Store) CaptureTargets(ctx context.Context, userID string) ([]CaptureTarget, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT l.id::text, COALESCE(e.fields->'name'->>'value',''), CASE WHEN l.owner_id = $1 THEN 'owner' ELSE m.role END
FROM lists l
JOIN entities e ON e.type='list' AND e.id = l.id
LEFT JOIN list_members m ON m.list_id = l.id AND m.user_id = $1
WHERE (l.owner_id = $1 OR m.role = 'editor')
  AND COALESCE((e.fields->'deleted'->>'value')::boolean, false) = false`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CaptureTarget{}
	for rows.Next() {
		var t CaptureTarget
		if err := rows.Scan(&t.ID, &t.Name, &t.Role); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		return a < b || (a == b && out[i].ID < out[j].ID)
	})
	return out, rows.Err()
}

// CaptureReq is one saved item: a link, or just words (a task you said out loud).
// Exactly one of ListID and NewList is set. URL may be empty if there is a Title.
type CaptureReq struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	ListID  string `json:"listId"`
	NewList string `json:"newList"`
	// Due is an optional due date, "YYYY-MM-DD".
	Due string `json:"due"`
	// ID is an optional id for the new task (a lower-case UUID the client makes up). It makes a
	// retry safe: if the first attempt reached the server but the reply was lost, sending the
	// same id again returns that task instead of adding a second one.
	ID string `json:"id"`
}

type CaptureRes struct {
	ListID    string `json:"listId"`
	ListName  string `json:"listName"`
	TaskID    string `json:"taskId"`
	Duplicate bool   `json:"duplicate"` // the link was already in the list; nothing was added
}

// CanonicalURL is the form a link is kept and compared in: the fragment (the
// "#section" part) is dropped, since it names a place in the page, not another page.
func CanonicalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Fragment = ""
	return u.String()
}

func truncate(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes])
}

// Capture saves a link as a task at the top of a list, creating the list if
// asked. It goes through the ordinary sync path as the person, so permissions,
// versions and live updates all apply and every device receives it normally.
func (s *Store) Capture(ctx context.Context, userID string, r CaptureReq) (CaptureRes, error) {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrBadRequest}, a...)...)
	}
	r.URL = strings.TrimSpace(r.URL)
	if r.URL != "" {
		if err := merge.CheckURL(r.URL); err != nil {
			return CaptureRes{}, bad("link %v", err)
		}
		r.URL = CanonicalURL(r.URL)
	} else if strings.TrimSpace(r.Title) == "" {
		return CaptureRes{}, bad("give a title, or a link")
	}
	r.Due = strings.TrimSpace(r.Due)
	if r.Due != "" {
		if _, err := time.Parse("2006-01-02", r.Due); err != nil {
			return CaptureRes{}, bad("due must be a date like 2026-12-01")
		}
	}
	if (r.ListID == "") == (strings.TrimSpace(r.NewList) == "") {
		return CaptureRes{}, bad("choose a list, or give a name for a new one (not both)")
	}
	title := truncate(strings.Join(strings.Fields(r.Title), " "), 500)
	if title == "" && r.URL != "" {
		if u, err := url.Parse(r.URL); err == nil {
			title = u.Hostname()
		}
	}
	summary := truncate(strings.TrimSpace(r.Summary), 10000)
	if strings.ContainsRune(title+summary, 0) {
		return CaptureRes{}, bad("text must not contain NUL characters")
	}

	if r.ID != "" {
		if !merge.ValidID(r.ID) {
			return CaptureRes{}, bad("id must be a lower-case UUID")
		}
		// Already added by an earlier attempt? Say so, and add nothing.
		var existingList string
		err := s.db.QueryRowContext(ctx, `SELECT list_id::text FROM entities WHERE type='task' AND id=$1`, r.ID).Scan(&existingList)
		if err == nil {
			if _, rerr := listRole(ctx, s.db, existingList, userID); rerr != nil {
				return CaptureRes{}, bad("that id is already in use") // someone else's; say nothing more
			}
			return CaptureRes{ListID: existingList, ListName: s.listName(ctx, existingList), TaskID: r.ID, Duplicate: true}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return CaptureRes{}, err
		}
	}

	var res CaptureRes
	var changes []merge.Change
	newList := strings.TrimSpace(r.NewList)
	listID := r.ListID

	if newList != "" {
		if utf8.RuneCountInString(newList) > 200 || strings.ContainsRune(newList, 0) {
			return CaptureRes{}, bad("a list name is up to 200 characters")
		}
		// Saving to "Watch later" twice must not make two lists.
		targets, err := s.CaptureTargets(ctx, userID)
		if err != nil {
			return CaptureRes{}, err
		}
		for _, t := range targets {
			if strings.EqualFold(t.Name, newList) {
				listID, newList = t.ID, ""
				break
			}
		}
	}
	if newList == "" {
		if !merge.ValidID(listID) {
			return CaptureRes{}, bad("bad list id")
		}
		role, err := listRole(ctx, s.db, listID, userID)
		if err != nil {
			return CaptureRes{}, err // not found, as for a list that does not exist
		}
		if role != "owner" && role != "editor" { // saving a link adds a task: an operator may not, any more than a viewer
			return CaptureRes{}, ErrForbidden
		}
	}

	pos := ""
	if newList == "" {
		rows, err := s.db.QueryContext(ctx, `
SELECT id::text, COALESCE(fields->'position'->>'value',''), COALESCE(fields->'url'->>'value',''), (fields->'parent_id'->>'value') IS NULL
FROM entities
WHERE type='task' AND list_id=$1 AND COALESCE((fields->'deleted'->>'value')::boolean, false) = false`, listID)
		if err != nil {
			return CaptureRes{}, err
		}
		for rows.Next() {
			var id, p, u string
			var top bool
			if err := rows.Scan(&id, &p, &u, &top); err != nil {
				rows.Close()
				return CaptureRes{}, err
			}
			if r.URL != "" && u == r.URL { // only links are deduplicated; the same words may be a new task
				rows.Close()
				res.ListID, res.TaskID, res.Duplicate = listID, id, true
				res.ListName = s.listName(ctx, listID)
				return res, nil
			}
			if top && p != "" && (pos == "" || p < pos) { // plain string order, as the clients use
				pos = p
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return CaptureRes{}, err
		}
	} else {
		listID = uuid.NewString()
		changes = append(changes, merge.Change{Type: merge.TypeList, ID: listID, Fields: map[string]merge.FieldState{
			"name": s.serverField(jsonString(newList)),
		}})
	}
	top, err := fracindex.Between("", pos) // before everything; "" means the list is empty
	if err != nil {
		return CaptureRes{}, err
	}
	taskID := r.ID
	if taskID == "" {
		taskID = uuid.NewString()
	}
	fields := map[string]merge.FieldState{
		"list_id":   s.serverField(jsonString(listID)),
		"parent_id": s.serverField(json.RawMessage("null")),
		"title":     s.serverField(jsonString(title)),
		"position":  s.serverField(jsonString(top)),
	}
	if r.URL != "" {
		fields["url"] = s.serverField(jsonString(r.URL))
	}
	if r.Due != "" {
		fields["due_date"] = s.serverField(jsonString(r.Due))
	}
	if summary != "" {
		fields["description"] = s.serverField(jsonString(summary))
	}
	changes = append(changes, merge.Change{Type: merge.TypeTask, ID: taskID, Fields: fields})
	if err := s.serverWrite(ctx, userID, changes); err != nil {
		if errors.Is(err, ErrBadRequest) || errors.Is(err, ErrForbidden) {
			return CaptureRes{}, err
		}
		return CaptureRes{}, err
	}
	res.ListID, res.TaskID = listID, taskID
	res.ListName = s.listName(ctx, listID)
	return res, nil
}

// serverField stamps a new value with the server clock.
func (s *Store) serverField(v json.RawMessage) merge.FieldState {
	return merge.FieldState{Value: v, Stamp: merge.Stamp(s.stampAfter(""))}
}

func (s *Store) listName(ctx context.Context, listID string) string {
	var name string
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(fields->'name'->>'value','') FROM entities WHERE type='list' AND id=$1`, listID).Scan(&name)
	return name
}
