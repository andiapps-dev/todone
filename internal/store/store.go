// Package store is ToDone's Postgres persistence: users, sharing, and the
// push/pull sync over the pure merge engine.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
)

// Event tells the API layer that something a connected client may care about
// has changed, so it can nudge them to pull. It carries no data on purpose:
// pulling is always the source of truth, a missed event only delays an update.
type Event struct {
	ListID  string
	Version int64  // the list's new version, for list changes
	UserID  string // set when one specific user's access changed
}

type Store struct {
	db     *sql.DB
	now    func() time.Time
	notify func(Event)
}

// SetNotifier registers a callback invoked (after commit) when a list changes
// or someone's access to a list changes. It must not block.
func (s *Store) SetNotifier(f func(Event)) { s.notify = f }

func (s *Store) emit(e Event) {
	if s.notify != nil {
		s.notify(e)
	}
}

// Audience returns every user who can currently see a list (owner and members).
func (s *Store) Audience(ctx context.Context, listID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT owner_id FROM lists WHERE id=$1
UNION SELECT user_id FROM list_members WHERE list_id=$1`, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ListMembers returns the people a list is shared with (the owner is separate).
func (s *Store) ListMembers(ctx context.Context, actorID, listID string) ([]Member, error) {
	if _, err := listRole(ctx, s.db, listID, actorID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id, u.username, u.display_name, m.role FROM list_members m JOIN users u ON u.id=m.user_id
WHERE m.list_id=$1 ORDER BY u.username`, listID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.DisplayName, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// openRaw opens a bare connection pool (no migrations); used by tests to reset
// a disposable database.
func openRaw(dsn string) (*sql.DB, error) { return sql.Open("postgres", dsn) }

// migrate applies embedded migrations in filename order, once each. An
// advisory lock keeps two starting pods from racing.
func (s *Store) migrate() error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(727274)`); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock(727274)`)

	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		var done bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, name).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(name) VALUES($1)`, name); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- users ----

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// UpsertUser creates or refreshes the local user for an OIDC login.
func (s *Store) UpsertUser(ctx context.Context, sub, username, displayName string) (User, error) {
	if sub == "" || username == "" {
		return User{}, errors.New("sub and username are required")
	}
	var u User
	err := s.db.QueryRowContext(ctx, `
INSERT INTO users(id, sub, username, display_name) VALUES($1,$2,$3,$4)
ON CONFLICT (sub) DO UPDATE SET username=EXCLUDED.username, display_name=EXCLUDED.display_name
RETURNING id, username, display_name`, uuid.NewString(), sub, strings.ToLower(username), displayName).Scan(&u.ID, &u.Username, &u.DisplayName)
	return u, err
}

func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `SELECT id, username, display_name FROM users WHERE username=$1`, strings.ToLower(username)).Scan(&u.ID, &u.Username, &u.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// ---- sharing ----

// listRole returns "owner", "editor" or "viewer"; ErrNotFound if the user has
// no access (deliberately the same answer as "list does not exist").
func listRole(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, listID, userID string) (string, error) {
	var owner string
	err := q.QueryRowContext(ctx, `SELECT owner_id FROM lists WHERE id=$1`, listID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if owner == userID {
		return "owner", nil
	}
	var role string
	err = q.QueryRowContext(ctx, `SELECT role FROM list_members WHERE list_id=$1 AND user_id=$2`, listID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return role, err
}

// SetMember shares a list with a user, or changes their role. Owner only.
func (s *Store) SetMember(ctx context.Context, ownerID, listID, userID, role string) error {
	if role != "editor" && role != "viewer" {
		return fmt.Errorf("role must be editor or viewer")
	}
	r, err := listRole(ctx, s.db, listID, ownerID)
	if err != nil {
		return err
	}
	if r != "owner" {
		return ErrForbidden
	}
	if userID == ownerID {
		return errors.New("the owner is already a collaborator")
	}
	if _, err = s.db.ExecContext(ctx, `
INSERT INTO list_members(list_id,user_id,role) VALUES($1,$2,$3)
ON CONFLICT (list_id,user_id) DO UPDATE SET role=EXCLUDED.role`, listID, userID, role); err != nil {
		return err
	}
	s.emit(Event{ListID: listID, UserID: userID})
	return nil
}

// RemoveMember stops sharing. The owner can remove anyone; a member can
// remove themselves (leave the list).
func (s *Store) RemoveMember(ctx context.Context, actorID, listID, userID string) error {
	r, err := listRole(ctx, s.db, listID, actorID)
	if err != nil {
		return err
	}
	if r != "owner" && actorID != userID {
		return ErrForbidden
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM list_members WHERE list_id=$1 AND user_id=$2`, listID, userID); err != nil {
		return err
	}
	s.emit(Event{ListID: listID, UserID: userID})
	return nil
}

// ---- conflicts ----

type Conflict struct {
	ID          int64  `json:"id"`
	ListID      string `json:"listId"`
	EntityType  string `json:"entityType"`
	EntityID    string `json:"entityId"`
	Field       string `json:"field"`
	LoserValue  string `json:"yourValue"`
	WinnerValue string `json:"keptValue"`
	LoserStamp  string `json:"yourStamp"`
	WinnerStamp string `json:"keptStamp"`
}

func (s *Store) Conflicts(ctx context.Context, userID string) ([]Conflict, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, list_id, entity_type, entity_id, field, loser_value::text, winner_value::text, loser_stamp, winner_stamp
FROM conflicts WHERE loser_user=$1 AND dismissed_at IS NULL ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conflict{}
	for rows.Next() {
		var c Conflict
		if err := rows.Scan(&c.ID, &c.ListID, &c.EntityType, &c.EntityID, &c.Field, &c.LoserValue, &c.WinnerValue, &c.LoserStamp, &c.WinnerStamp); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) DismissConflict(ctx context.Context, userID string, id int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE conflicts SET dismissed_at=now() WHERE id=$1 AND loser_user=$2 AND dismissed_at IS NULL`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
