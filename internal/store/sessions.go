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
		`INSERT INTO sessions(token_hash,user_id,expires_at,user_agent) VALUES($1,$2,$3,$4)`,
		hashToken(token), userID, s.now().Add(ttl), userAgent)
	return token, err
}

// slideAfter: extending the expiry on every request would turn each read into
// a write, so a session is only refreshed when it has aged this much.
const slideAfter = time.Hour

// SessionUser resolves a cookie token to its user, sliding the expiry forward
// (to now+ttl) so an actively used session never expires. ErrNotFound covers
// unknown, expired and tampered tokens alike.
func (s *Store) SessionUser(ctx context.Context, token string, ttl time.Duration) (User, error) {
	var u User
	var expires, seen time.Time
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, se.expires_at, se.last_seen
FROM sessions se JOIN users u ON u.id = se.user_id
WHERE se.token_hash = $1`, hashToken(token)).Scan(&u.ID, &u.Username, &u.DisplayName, &expires, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	now := s.now()
	if !expires.After(now) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashToken(token))
		return User{}, ErrNotFound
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

// PurgeSessions removes expired sessions; call it occasionally.
func (s *Store) PurgeSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < $1`, s.now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetClock lets tests move time (session expiry) without sleeping.
func (s *Store) SetClock(now func() time.Time) { s.now = now }
