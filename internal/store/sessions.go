package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateSession starts a login session and returns the opaque token to put in
// the cookie. The token is 256 random bits; only its hash is stored.
func (s *Store) CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(token_hash,user_id,expires_at,user_agent,last_seen) VALUES($1,$2,$3,$4,$5)`,
		hashToken(token), userID, s.now().Add(ttl), userAgent, s.now())
	return token, err
}

// slideAfter: extending the expiry on every request would turn each read into
// a write, so a session is only refreshed when it has aged this much.
const slideAfter = time.Hour

// SessionUser resolves a cookie token to its user, sliding the expiry forward
// (to now+ttl) so a session in use does not run out; one not used for ttl is
// over (up to the hard limit, SetSessionMaxAge). ErrNotFound covers unknown,
// expired and tampered tokens alike.
func (s *Store) SessionUser(ctx context.Context, token string, ttl time.Duration) (User, error) {
	var u User
	var created, expires, seen time.Time
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.is_admin, u.disabled, COALESCE(EXTRACT(EPOCH FROM u.avatar_at)::bigint, 0), se.created_at, se.expires_at, se.last_seen
FROM sessions se JOIN users u ON u.id = se.user_id
WHERE se.token_hash = $1`, hashToken(token)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Disabled, &u.AvatarV, &created, &expires, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	now := s.now()
	// A blocked person's sessions are dead on the spot, even unexpired ones.
	if u.Disabled {
		return User{}, ErrNotFound
	}
	// Sliding expiry keeps an active person signed in, but only up to a hard
	// limit: after that they sign in through Authelia again, which re-checks
	// their LDAP group. Without it, being removed from the group would never
	// take effect for someone who uses the app daily.
	if s.maxSessionAge > 0 && now.Sub(created) > s.maxSessionAge {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashToken(token))
		return User{}, ErrNotFound
	}
	// last_seen as well as the stored expiry: sessions made when the idle limit was longer end by today's.
	if !expires.After(now) || now.Sub(seen) > ttl {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashToken(token))
		return User{}, ErrNotFound
	}
	// Group membership is only checked at sign-in, and a session in use can last indefinitely.
	// So admin power is believed only for a while after that check: an admin
	// demoted in LDAP loses it within adminFresh, not when the session expires.
	if u.IsAdmin && s.adminFresh > 0 && now.Sub(created) > s.adminFresh {
		u.IsAdmin = false
		u.AdminLapsed = true
	}
	if now.Sub(seen) > slideAfter {
		_, _ = s.db.ExecContext(ctx, `UPDATE sessions SET last_seen=$2, expires_at=$3 WHERE token_hash=$1`, hashToken(token), now, now.Add(ttl))
	}
	return u, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashToken(token))
	return err
}

// PurgeSessions removes sessions that have run out, by their expiry or by not
// having been used for idle; call it occasionally.
func (s *Store) PurgeSessions(ctx context.Context, idle time.Duration) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < $1 OR last_seen < $2`, s.now(), s.now().Add(-idle))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetClock lets tests move time (session expiry) without sleeping.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// SetSessionMaxAge sets the hard limit on how long one sign-in can last,
// however actively it is used (0 = no limit).
func (s *Store) SetSessionMaxAge(d time.Duration) { s.maxSessionAge = d }

// SetAdminFresh sets how long after signing in a session is still trusted as an
// admin's (0 = for as long as the session lasts). Signing in again, which asks
// Authelia for the person's groups afresh, starts the clock over.
func (s *Store) SetAdminFresh(d time.Duration) { s.adminFresh = d }

// MaxAvatarBytes is the most a stored picture may take; the app sends about 10 KB.
const MaxAvatarBytes = 200 << 10

// SetAvatar keeps a person's picture (a JPEG), replacing any earlier one.
// It returns the picture's new version (see User.AvatarV).
func (s *Store) SetAvatar(ctx context.Context, userID string, jpeg []byte) (int64, error) {
	at := s.now()
	_, err := s.db.ExecContext(ctx, `UPDATE users SET avatar=$2, avatar_at=$3 WHERE id=$1`, userID, jpeg, at)
	return at.Unix(), err
}

// ClearAvatar removes a person's picture, so their initial shows again.
func (s *Store) ClearAvatar(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET avatar=NULL, avatar_at=$2 WHERE id=$1`, userID, s.now())
	return err
}

// Avatar is a person's picture, or ErrNotFound when they have none.
func (s *Store) Avatar(ctx context.Context, userID string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT avatar FROM users WHERE id=$1`, userID).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && b == nil) {
		return nil, ErrNotFound
	}
	return b, err
}
