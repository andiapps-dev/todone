package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TokenPrefix marks a capture token, so a leaked one is recognisable (and
// secret scanners can find it).
const TokenPrefix = "tdn_"

// MaxTokens is how many capture tokens one person may hold.
const MaxTokens = 10

type APIToken struct {
	ID         int64      `json:"id"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// CreateToken makes a capture token for a person. The secret is returned once;
// only its hash is kept.
func (s *Store) CreateToken(ctx context.Context, userID, label string) (string, APIToken, error) {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 60 {
		return "", APIToken{}, fmt.Errorf("%w: give the token a name of up to 60 characters", ErrBadRequest)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM api_tokens WHERE user_id=$1`, userID).Scan(&n); err != nil {
		return "", APIToken{}, err
	}
	if n >= MaxTokens {
		return "", APIToken{}, fmt.Errorf("%w: you already have %d tokens; delete one first", ErrBadRequest, MaxTokens)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", APIToken{}, err
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	t := APIToken{Label: label}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO api_tokens(user_id, token_hash, label) VALUES($1,$2,$3) RETURNING id, created_at`,
		userID, hashToken(token), label).Scan(&t.ID, &t.CreatedAt)
	return token, t, err
}

// SetTokenIdle sets how long a connection code may go unused before it stops
// working (0 = for ever). Without it a code outlives the phone it was typed into.
func (s *Store) SetTokenIdle(d time.Duration) { s.tokenIdle = d }

// PurgeTokens removes codes that have gone unused too long, so they leave the
// person's list and make room; call it occasionally.
func (s *Store) PurgeTokens(ctx context.Context) (int64, error) {
	if s.tokenIdle <= 0 {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE COALESCE(last_used_at, created_at) < $1`, s.now().Add(-s.tokenIdle))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// TokenUser resolves a capture token to its owner. ErrNotFound covers unknown
// tokens, tokens unused for too long and tokens of a person an admin has
// blocked. A token never makes anyone an admin.
func (s *Store) TokenUser(ctx context.Context, token string) (User, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return User{}, ErrNotFound
	}
	var u User
	var id int64
	var last *time.Time
	var made time.Time
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.disabled, t.id, t.last_used_at, t.created_at
FROM api_tokens t JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1`, hashToken(token)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Disabled, &id, &last, &made)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if u.Disabled {
		return User{}, ErrNotFound
	}
	now := s.now()
	used := made
	if last != nil {
		used = *last
	}
	if s.tokenIdle > 0 && now.Sub(used) > s.tokenIdle {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id=$1`, id)
		return User{}, ErrNotFound
	}
	if last == nil || now.Sub(*last) > slideAfter { // not a write per request
		_, _ = s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=$2 WHERE id=$1`, id, now)
	}
	return u, nil
}

func (s *Store) Tokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label, created_at, last_used_at FROM api_tokens WHERE user_id=$1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Label, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken revokes one of the person's own tokens at once.
func (s *Store) DeleteToken(ctx context.Context, userID string, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
