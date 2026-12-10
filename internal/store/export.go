package store

import (
	"context"
	"encoding/json"
	"sort"
	"time"
)

// Export is everything a person can see, as plain JSON they can keep: no sync stamps, no deleted things.
type Export struct {
	App        string       `json:"app"`
	Version    string       `json:"version"`
	ExportedAt time.Time    `json:"exportedAt"`
	User       ExportUser   `json:"user"`
	Lists      []ExportList `json:"lists"`
}

type ExportUser struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// ExportList is one list the person owns or is a member of, with its tasks (subtasks refer to their parent by
// parent_id) and the person's own reminders on them. Other people's reminders are theirs, and are not here.
type ExportList struct {
	ID        string           `json:"id"`
	Role      string           `json:"role"` // owner, editor or viewer
	Fields    map[string]any   `json:"fields"`
	Tasks     []map[string]any `json:"tasks"`
	Reminders []map[string]any `json:"reminders"`
	// Categories are the list's own, which a task names by id in its category_id.
	Categories []map[string]any `json:"categories"`
}

// ExportAll collects what userID can see. Deleted lists, tasks and reminders are left out.
func (s *Store) ExportAll(ctx context.Context, userID, appVersion string) (Export, error) {
	out := Export{App: "ToDone", Version: appVersion, ExportedAt: s.now().UTC(), Lists: []ExportList{}}
	if err := s.db.QueryRowContext(ctx, `SELECT username, display_name FROM users WHERE id=$1`, userID).Scan(&out.User.Username, &out.User.DisplayName); err != nil {
		return Export{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT e.type, e.id::text, e.list_id::text,
       CASE WHEN l.owner_id = $1 THEN 'owner' ELSE m.role END, e.fields
FROM entities e
JOIN lists l ON l.id = e.list_id
LEFT JOIN list_members m ON m.list_id = l.id AND m.user_id = $1
WHERE (l.owner_id = $1 OR m.user_id = $1)
  AND (e.type <> 'reminder' OR e.owner_id = $1)
ORDER BY e.list_id, e.type, e.id`, userID)
	if err != nil {
		return Export{}, err
	}
	defer rows.Close()
	byList := map[string]*ExportList{}
	deleted := map[string]bool{} // task ids that are deleted, so what hangs below them can be left out too
	var order []string
	for rows.Next() {
		var typ, id, listID, role string
		var raw []byte
		if err := rows.Scan(&typ, &id, &listID, &role, &raw); err != nil {
			return Export{}, err
		}
		var fields map[string]struct {
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return Export{}, err
		}
		plain := map[string]any{}
		gone := false
		for k, f := range fields {
			var v any
			if err := json.Unmarshal(f.Value, &v); err != nil {
				continue
			}
			if k == "deleted" {
				gone, _ = v.(bool)
				continue
			}
			plain[k] = v
		}
		if gone && typ == "task" {
			deleted[id] = true
		}
		l := byList[listID]
		if l == nil {
			l = &ExportList{ID: listID, Role: role, Fields: map[string]any{}, Tasks: []map[string]any{}, Reminders: []map[string]any{}, Categories: []map[string]any{}}
			byList[listID] = l
			order = append(order, listID)
		}
		switch {
		case typ == "list":
			if gone {
				l.Role = "deleted"
			}
			l.Fields = plain
		case gone:
		case typ == "task":
			plain["id"] = id
			l.Tasks = append(l.Tasks, plain)
		case typ == "reminder":
			plain["id"] = id
			l.Reminders = append(l.Reminders, plain)
		case typ == "category":
			plain["id"] = id
			l.Categories = append(l.Categories, plain)
		}
	}
	if err := rows.Err(); err != nil {
		return Export{}, err
	}
	for _, id := range order {
		l := byList[id]
		if l.Role == "deleted" {
			continue
		}
		l.Tasks = withoutHidden(l.Tasks, deleted)
		out.Lists = append(out.Lists, *l)
	}
	sort.SliceStable(out.Lists, func(i, j int) bool {
		a, _ := out.Lists[i].Fields["name"].(string)
		b, _ := out.Lists[j].Fields["name"].(string)
		return a < b
	})
	return out, nil
}

// withoutHidden drops every task that has a deleted task anywhere above it. Deleting a task hides what is
// nested under it (those rows stay in the database, and come back if the task is restored), so the export
// must not list them as live: they would point at a parent that is not in the file.
func withoutHidden(tasks []map[string]any, deleted map[string]bool) []map[string]any {
	for changed := true; changed; {
		changed = false
		kept := tasks[:0]
		for _, t := range tasks {
			if p, _ := t["parent_id"].(string); p != "" && deleted[p] {
				deleted[t["id"].(string)] = true
				changed = true
				continue
			}
			kept = append(kept, t)
		}
		tasks = kept
	}
	return tasks
}
