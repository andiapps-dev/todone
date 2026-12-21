package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Local accounts: people ToDone itself knows, with a password, for a server that has no identity provider.

// ErrUsernameTaken is a local account that already exists under that name.
var ErrUsernameTaken = errors.New("that username is taken")

// LocalUser is a local account as the sign-in needs it.
type LocalUser struct {
	User
	PasswordHash string // empty until the person has chosen a password
}

// CreateLocalUser makes an account that has no password yet. The caller then gives the person a link (CreateLink) or
// sets one (SetPassword).
func (s *Store) CreateLocalUser(ctx context.Context, username, displayName string, isAdmin bool) (User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return User{}, errors.New("a username is required")
	}
	var u User
	err := s.db.QueryRowContext(ctx, `
INSERT INTO users(id, sub, username, display_name, is_admin, local, groups) VALUES($1,$2,$3,$4,$5,true,'{}')
ON CONFLICT DO NOTHING
RETURNING id, username, display_name, is_admin, disabled`,
		uuid.NewString(), "local:"+username, username, displayName, isAdmin).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUsernameTaken
	}
	s.welcome(ctx, u.ID, true, err)
	return u, err
}

// LocalUserByName finds a local account by username. ErrNotFound covers no such person and a person who signs in
// another way, so neither can be told apart.
func (s *Store) LocalUserByName(ctx context.Context, username string) (LocalUser, error) {
	var u LocalUser
	err := s.db.QueryRowContext(ctx, `
SELECT id, username, display_name, is_admin, disabled, COALESCE(password_hash, '')
FROM users WHERE local AND username=$1`, strings.ToLower(strings.TrimSpace(username))).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return LocalUser{}, ErrNotFound
	}
	return u, err
}

// LocalUserByID is LocalUserByName by id.
func (s *Store) LocalUserByID(ctx context.Context, id string) (LocalUser, error) {
	var u LocalUser
	err := s.db.QueryRowContext(ctx, `
SELECT id, username, display_name, is_admin, disabled, COALESCE(password_hash, '')
FROM users WHERE local AND id=$1`, id).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return LocalUser{}, ErrNotFound
	}
	return u, err
}

// HasLocalAdmin is whether any local account can both sign in and administer the server: the first-run setup runs
// until one can. An admin who has no password yet does not count, so a setup that stopped half way is offered again.
func (s *Store) HasLocalAdmin(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE local AND is_admin AND NOT disabled AND password_hash IS NOT NULL`).Scan(&n)
	return n > 0, err
}

// SetPassword stores a password hash for a local account and ends every session, API key and connection code the person has, so a password that
// was guessed, or lost along with a phone, stops mattering the moment it is changed. Their open links die with them.
func (s *Store) SetPassword(ctx context.Context, userID, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash=$2, password_changed_at=now() WHERE id=$1 AND local`, userID, hash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_links SET used_at=now() WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return err
	}
	if err = s.endTokens(ctx, tx, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// endTokens ends every API key and connection code a person has, writing each one's end into their key history first.
// A new password has to stop everything the old one made possible, and a key made while signed in is one of those.
func (s *Store) endTokens(ctx context.Context, tx *sql.Tx, userID string) error {
	src := sourceOf(ctx)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO api_key_events(user_id, key_id, key_label, key_prefix, scopes, event, from_addr, agent, at)
SELECT user_id, id, label, prefix, scopes, 'password_changed', $2, $3, $4 FROM api_tokens WHERE user_id=$1`, userID, src.From, src.Agent, s.now()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id=$1`, userID)
	return err
}

// MarkSignedIn records a successful sign-in.
func (s *Store) MarkSignedIn(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, userID)
	return err
}

// Link kinds.
const (
	LinkInvite = "invite" // a new person choosing their first password
	LinkReset  = "reset"  // a person who has lost theirs
)

// CreateLink makes a one-time link for a local account and returns its secret, which is shown once and never stored.
// Any older open link for the same person is cancelled: only the newest works. createdBy is empty for the server's own
// first-run link.
func (s *Store) CreateLink(ctx context.Context, userID, kind, createdBy string, ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	secret := base64.RawURLEncoding.EncodeToString(b)
	var by any
	if createdBy != "" {
		by = createdBy
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var ok bool
	if err = tx.QueryRowContext(ctx, `SELECT true FROM users WHERE id=$1 AND local`, userID).Scan(&ok); errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_links SET used_at=now() WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO account_links(token_hash,user_id,kind,created_by,expires_at) VALUES($1,$2,$3,$4,$5)`,
		hashToken(secret), userID, kind, by, s.now().Add(ttl)); err != nil {
		return "", err
	}
	return secret, tx.Commit()
}

// LinkUser says who an open link is for and what kind it is, without using it up. ErrNotFound is unknown, used,
// expired, and for an account that has been turned off.
func (s *Store) LinkUser(ctx context.Context, secret string) (User, string, error) {
	var u User
	var kind string
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.is_admin, u.disabled, l.kind
FROM account_links l JOIN users u ON u.id = l.user_id
WHERE l.token_hash=$1 AND l.used_at IS NULL AND l.expires_at > $2 AND NOT u.disabled`, hashToken(secret), s.now()).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNotFound
	}
	return u, kind, err
}

// UseLink spends a link: it sets the person's password and ends their sessions in one step, so a link cannot be
// used twice even by two requests at once. It returns whoever the link was for.
func (s *Store) UseLink(ctx context.Context, secret, hash string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var u User
	err = tx.QueryRowContext(ctx, `
UPDATE account_links l SET used_at=now()
FROM users u
WHERE l.token_hash=$1 AND l.used_at IS NULL AND l.expires_at > $2 AND u.id = l.user_id AND NOT u.disabled
RETURNING u.id, u.username, u.display_name, u.is_admin`, hashToken(secret), s.now()).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET password_hash=$2, password_changed_at=now(), last_login_at=now() WHERE id=$1`, u.ID, hash); err != nil {
		return User{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=$1`, u.ID); err != nil {
		return User{}, err
	}
	if err = s.endTokens(ctx, tx, u.ID); err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// ErrLastAdmin is a change that would leave a local server with nobody who can administer it.
var ErrLastAdmin = errors.New("there must be at least one admin")

// SetLocalAdmin makes a local person an admin or not. It refuses to take the last admin's power away, which would
// leave nobody able to put it back.
func (s *Store) SetLocalAdmin(ctx context.Context, userID string, admin bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if !admin {
		// Lock the admins so two people demoting each other at once cannot both pass the check.
		ids, err := queryStrings(ctx, tx, `SELECT id::text FROM users WHERE local AND is_admin AND NOT disabled FOR UPDATE`)
		if err != nil {
			return err
		}
		others := 0
		for _, id := range ids {
			if id != userID {
				others++
			}
		}
		if others == 0 {
			return ErrLastAdmin
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET is_admin=$2 WHERE id=$1 AND local`, userID, admin)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// SetLocalDisplayName changes the name shown for a local account (the username does not change).
func (s *Store) SetLocalDisplayName(ctx context.Context, userID, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET display_name=$2 WHERE id=$1 AND local`, userID, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
