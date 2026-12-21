package store

import (
	"context"
	"strings"
)

// Person is someone who can be chosen to share a list with.
type Person struct {
	ID          string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

const maxPeople = 10

// likeEscape makes user text safe inside a LIKE pattern.
func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// SearchPeople finds people to share a list with. This is a family app where
// only members of the ToDone LDAP group can sign in, so everyone who has
// signed in may be offered to everyone else. The caller and anyone an admin
// has blocked are left out.
//
// With no text it returns the people the caller already shares lists with (as
// owner, member or co-member), so the usual choices are one tap away. With
// text it matches the start of a username or any part of a display name,
// username matches first.
//
// exact is for a server that lets strangers register: anyone could then browse the whole directory, so text finds only
// the person whose username is exactly what was typed (the empty search, people already shared with, is unchanged).
func (s *Store) SearchPeople(ctx context.Context, userID, q string, exact bool) ([]Person, error) {
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "@"))
	var query string
	args := []any{userID}
	if q == "" {
		query = `
SELECT DISTINCT u.id, u.username, u.display_name FROM users u
WHERE u.id <> $1 AND NOT u.disabled AND u.id IN (
    SELECT m.user_id FROM list_members m JOIN lists l ON l.id = m.list_id WHERE l.owner_id = $1
  UNION SELECT l.owner_id FROM lists l JOIN list_members m ON m.list_id = l.id WHERE m.user_id = $1
  UNION SELECT m2.user_id FROM list_members m1 JOIN list_members m2 ON m2.list_id = m1.list_id WHERE m1.user_id = $1
)
ORDER BY u.username LIMIT 10`
	} else if exact {
		args = append(args, strings.ToLower(q))
		query = `
SELECT u.id, u.username, u.display_name FROM users u
WHERE u.id <> $1 AND NOT u.disabled AND lower(u.username) = $2 LIMIT 1`
	} else {
		esc := likeEscape(strings.ToLower(q))
		args = append(args, esc+"%", "%"+esc+"%")
		query = `
SELECT u.id, u.username, u.display_name FROM users u
WHERE u.id <> $1 AND NOT u.disabled
  AND (lower(u.username) LIKE $2 ESCAPE '\' OR lower(u.display_name) LIKE $3 ESCAPE '\')
ORDER BY (lower(u.username) LIKE $2 ESCAPE '\') DESC, u.username LIMIT 10`
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Username, &p.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
