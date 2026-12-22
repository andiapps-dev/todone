// Package store is ToDone's Postgres persistence: users, sharing, and the
// push/pull sync over the pure merge engine.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	_ "github.com/lib/pq"
	"todone-web-api/internal/hlc"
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
	// onAssigned is told about tasks just given to someone else (see SetAssignHandler).
	onAssigned func([]Assignment)
	// srv stamps edits the server makes on a person's behalf (the notification
	// buttons). Its node id never collides with a device's.
	srv *hlc.Clock
	// maxSessionAge caps a sign-in's lifetime even when sliding expiry would extend it.
	maxSessionAge time.Duration
	tokenIdle     time.Duration // see SetTokenIdle
	// adminFresh limits how long a session is believed to belong to an admin.
	adminFresh time.Duration
	// speechClock, if set, is what spoken dates are read against (tests).
	speechClock func() time.Time
	// attach is where files on tasks are kept, and their limits (see SetAttachments).
	attach AttachmentSettings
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
	return audienceOf(ctx, s.db, listID)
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
	srvClock, err := hlc.New("srv")
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, now: time.Now, srv: srvClock}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Ping reports whether the database answers (the readiness check).
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// openRaw opens a bare connection pool (no migrations); used by tests to reset
// a disposable database.
func openRaw(dsn string) (*sql.DB, error) { return sql.Open("postgres", dsn) }

// migrate applies embedded migrations in filename order, once each. An
// advisory lock keeps two starting pods from racing.
func (s *Store) migrate() error {
	return MigrateOnly(context.Background(), s.db, nil)
}

// MigrationNames lists the embedded migrations, in the order they apply.
func MigrationNames() ([]string, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// MigrateOnly applies the embedded migrations that `only` allows (nil allows all), once each. Open uses it to apply
// everything; the dev seeding tool uses it to rebuild a database exactly as production's is, so that starting the
// newer server on it then runs the new migrations over a copy of real data.
func MigrateOnly(ctx context.Context, db *sql.DB, only func(name string) bool) error {
	conn, err := db.Conn(ctx)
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
	names, err := MigrationNames()
	if err != nil {
		return err
	}
	for _, name := range names {
		if only != nil && !only(name) {
			continue
		}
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
	// IsAdmin comes from the App-ToDone-Admin LDAP group, refreshed at sign-in.
	IsAdmin bool `json:"isAdmin"`
	// AdminLapsed is true for a member of the admin group whose last sign-in is too old to be trusted with admin
	// power (see SetAdminFresh). The app still offers the admin page, which asks them to sign in again.
	AdminLapsed bool `json:"adminLapsed,omitempty"`
	// AvatarV is when the person's picture last changed (Unix seconds), 0 for none. It makes the picture's address change.
	AvatarV int64 `json:"avatarV,omitempty"`
	// Disabled is an admin's block; it is never sent to clients.
	Disabled bool `json:"-"`
}

// UpsertUser creates or refreshes a local user without the sign-in extras (tests and tools use it). A real sign-in
// goes through UpsertUserAccess, which also gives a new person their Inbox.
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

// welcome gives a person who has just been created their Inbox. A failure is logged and never stops the sign-in: the
// Inbox is made the first time something is captured anyway.
func (s *Store) welcome(ctx context.Context, userID string, created bool, err error) {
	if err != nil || !created {
		return
	}
	if e := s.EnsureInbox(ctx, userID); e != nil {
		slog.Warn("could not make the new person's Inbox", "user", userID, "err", e)
	}
}

// UpsertUserAccess is UpsertUser for a real sign-in: it also records the
// person's LDAP groups and admin status as Authelia just reported them.
func (s *Store) UpsertUserAccess(ctx context.Context, sub, username, displayName string, groups []string, isAdmin bool) (User, error) {
	if sub == "" || username == "" {
		return User{}, errors.New("sub and username are required")
	}
	if groups == nil {
		groups = []string{}
	}
	var u User
	var created bool
	err := s.db.QueryRowContext(ctx, `
INSERT INTO users(id, sub, username, display_name, groups, is_admin, last_login_at) VALUES($1,$2,$3,$4,$5,$6,now())
ON CONFLICT (sub) DO UPDATE SET username=EXCLUDED.username, display_name=EXCLUDED.display_name,
  groups=EXCLUDED.groups, is_admin=EXCLUDED.is_admin, last_login_at=now()
RETURNING id, username, display_name, is_admin, disabled, (xmax = 0)`,
		uuid.NewString(), sub, strings.ToLower(username), displayName, pq.Array(groups), isAdmin).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled, &created)
	s.welcome(ctx, u.ID, created, err)
	return u, err
}

// DenyAccess ends every session of the person with this identity. It is called
// when a sign-in is refused for lack of group membership, so someone removed
// from the group loses the sessions they already hold.
func (s *Store) DenyAccess(ctx context.Context, sub string) error {
	_, err := s.db.ExecContext(ctx, `
DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE sub=$1)`, sub)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id IN (SELECT id FROM users WHERE sub=$1)`, sub); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE users SET groups='{}', is_admin=false WHERE sub=$1`, sub)
	return err
}

func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `SELECT id, username, display_name FROM users WHERE username=$1`, strings.ToLower(username)).Scan(&u.ID, &u.Username, &u.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// UserByID finds a person by their id.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `SELECT id, username, display_name FROM users WHERE id=$1`, id).Scan(&u.ID, &u.Username, &u.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// ---- sharing ----

// listRole returns "owner", "editor", "helper" or "viewer"; ErrNotFound if the user has
// no access (deliberately the same answer as "list does not exist").
func listRole(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, listID, userID string) (string, error) {
	if !inScope(ctx, listID) { // a key limited to some lists reaches no others
		return "", ErrNotFound
	}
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
	if role != "editor" && role != "helper" && role != "viewer" {
		return fmt.Errorf("role must be editor, helper or viewer")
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
SELECT c.id, c.list_id, c.entity_type, c.entity_id, c.field, c.loser_value::text, c.winner_value::text, c.loser_stamp, c.winner_stamp
FROM conflicts c WHERE c.loser_user=$1 AND c.dismissed_at IS NULL
  AND (EXISTS (SELECT 1 FROM lists l WHERE l.id = c.list_id AND l.owner_id = $1)
    OR EXISTS (SELECT 1 FROM list_members m WHERE m.list_id = c.list_id AND m.user_id = $1))
ORDER BY c.id`, userID)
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
