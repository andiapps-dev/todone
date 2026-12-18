package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lib/pq"
)

// TokenPrefix marks a capture token, so a leaked one is recognisable (and
// secret scanners can find it).
const TokenPrefix = "tdn_"

// ErrKeyLimit is the person already holding the most keys allowed.
var ErrKeyLimit = errors.New("you already have 5 keys, which is the most; delete one first")

// MaxTokens is how many API keys one person may hold. A person who already held more (the limit was 10) keeps them
// and can make no new one until they are under it.
const MaxTokens = 5

// The scopes a key may carry. "write" includes "read" and "capture"; "read" and "capture" are separate.
const (
	ScopeCapture = "capture"
	ScopeRead    = "read"
	ScopeWrite   = "write"
)

// Scopes is every scope there is, in the order they are shown.
var Scopes = []string{ScopeCapture, ScopeRead, ScopeWrite}

// ScopeAllows reports whether a key holding these scopes may do something that needs `need`.
func ScopeAllows(held []string, need string) bool {
	for _, h := range held {
		if h == need || h == ScopeWrite {
			return true
		}
	}
	return false
}

type APIToken struct {
	ID         int64      `json:"id"`
	Label      string     `json:"label"`
	Scopes     []string   `json:"scopes"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	// Where and with what the key was last used (see Source): as the proxies reported it.
	LastUsedFrom  string `json:"lastUsedFrom"`
	LastUsedAgent string `json:"lastUsedAgent"`
	// Lists is the lists the key is limited to; nil is every list the person can see.
	Lists []string `json:"lists"`
}

// cleanScopes checks and orders a requested set of scopes; none means capture, what a code always was.
func cleanScopes(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{ScopeCapture}, nil
	}
	seen := map[string]bool{}
	for _, sc := range in {
		ok := false
		for _, k := range Scopes {
			ok = ok || sc == k
		}
		if !ok {
			return nil, fmt.Errorf("%w: unknown access %q (use capture, read or write)", ErrBadRequest, sc)
		}
		seen[sc] = true
	}
	out := []string{}
	for _, k := range Scopes {
		if seen[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

// CreateToken makes an API key for a person. The secret is returned once; only its hash is kept. The limit is
// checked under a lock for that person, so many requests at once cannot make more than the limit.
func (s *Store) CreateToken(ctx context.Context, userID, label string, scopes []string) (string, APIToken, error) {
	return s.CreateKey(ctx, userID, KeyIn{Label: label, Scopes: scopes})
}

// KeyIn is a key to make. Lists, when not nil, limits the key to those lists (each one the person can see).
type KeyIn struct {
	Label  string
	Scopes []string
	Lists  []string
}

// MaxKeyLists is the most lists one key can be limited to.
const MaxKeyLists = 50

// CreateKey makes an API key: what CreateToken does, and optionally limited to some lists.
func (s *Store) CreateKey(ctx context.Context, userID string, in KeyIn) (string, APIToken, error) {
	label, scopes := strings.TrimSpace(in.Label), in.Scopes
	lists, err := s.cleanKeyLists(ctx, userID, in.Lists)
	if err != nil {
		return "", APIToken{}, err
	}
	if label == "" || len([]rune(label)) > 60 {
		return "", APIToken{}, fmt.Errorf("%w: give the key a name of up to 60 characters", ErrBadRequest)
	}
	scopes, err = cleanScopes(scopes)
	if err != nil {
		return "", APIToken{}, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", APIToken{}, err
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	t := APIToken{Label: label, Scopes: scopes, Prefix: token[:len(TokenPrefix)+8], Lists: lists}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", APIToken{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "api_keys:"+userID); err != nil {
		return "", APIToken{}, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_tokens WHERE user_id=$1`, userID).Scan(&n); err != nil {
		return "", APIToken{}, err
	}
	if n >= MaxTokens {
		return "", APIToken{}, ErrKeyLimit
	}
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO api_tokens(user_id, token_hash, label, scopes, prefix, list_ids) VALUES($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		userID, hashToken(token), label, pq.Array(scopes), t.Prefix, listIDsArg(lists)).Scan(&t.ID, &t.CreatedAt); err != nil {
		return "", APIToken{}, err
	}
	if err := s.recordKeyEvent(ctx, tx, userID, t.ID, label, t.Prefix, scopes, "created"); err != nil {
		return "", APIToken{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", APIToken{}, err
	}
	slog.Info("api key created", "user", userID, "key", t.ID, "access", scopes, "from", sourceOf(ctx).From)
	return token, t, nil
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
	u, _, err := s.KeyUser(ctx, token)
	return u, err
}

// ErrOwnerSignIn is a key whose owner has not signed in to ToDone for as long as a session may last.
var ErrOwnerSignIn = errors.New("the owner of this key must sign in to ToDone again before it works")

// KeyInfo is a key as a request sees it: which one it is (to count its requests) and what it may do.
type KeyInfo struct {
	ID     int64
	Scopes []string
	Lists  []string // nil: every list; else only these
}

// KeyUser is TokenUser that also says which key it is and what it may do.
func (s *Store) KeyUser(ctx context.Context, token string) (User, KeyInfo, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return User{}, KeyInfo{}, ErrNotFound
	}
	var u User
	var id int64
	var scopes []string
	var last *time.Time
	var made time.Time
	var label, prefix, seenFrom, seenAgent string
	var lists []string
	var signedIn *time.Time
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.disabled, t.id, t.last_used_at, t.created_at, t.scopes, t.label, t.prefix, t.last_used_from, t.last_used_agent,
       t.list_ids::text[], u.last_login_at
FROM api_tokens t JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1`, hashToken(token)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Disabled, &id, &last, &made, pq.Array(&scopes), &label, &prefix, &seenFrom, &seenAgent, pq.Array(&lists), &signedIn)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, KeyInfo{}, ErrNotFound
	}
	if err != nil {
		return User{}, KeyInfo{}, err
	}
	if u.Disabled {
		return User{}, KeyInfo{}, ErrNotFound
	}
	now := s.now()
	// Group membership is only checked when the person signs in, and a key never expires by itself. So a key works only
	// as long as its owner could still hold a session (the same limit): after that they sign in again, which asks
	// Authelia whether they still belong. Without this a person removed from the group would keep working keys for ever.
	if s.maxSessionAge > 0 && signedIn != nil && now.Sub(*signedIn) > s.maxSessionAge {
		return User{}, KeyInfo{}, ErrOwnerSignIn
	}
	used := made
	if last != nil {
		used = *last
	}
	if s.tokenIdle > 0 && now.Sub(used) > s.tokenIdle {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id=$1`, id)
		return User{}, KeyInfo{}, ErrNotFound
	}
	// Written when the key was last used a while ago, or from somewhere or something new: not a write per request.
	src := sourceOf(ctx)
	if last == nil || now.Sub(*last) > slideAfter || src.From != seenFrom || src.Agent != seenAgent {
		_, _ = s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=$2, last_used_from=$3, last_used_agent=$4 WHERE id=$1`, id, now, src.From, src.Agent)
	}
	if last == nil { // the first time a key is used is worth a line in its history
		if err := s.recordKeyEvent(ctx, s.db, u.ID, id, label, prefix, scopes, "first_used"); err != nil {
			slog.Error("key audit", "err", err)
		}
	}
	return u, KeyInfo{ID: id, Scopes: scopes, Lists: lists}, nil
}

func (s *Store) Tokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label, scopes, prefix, created_at, last_used_at, last_used_from, last_used_agent, list_ids::text[] FROM api_tokens WHERE user_id=$1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Label, pq.Array(&t.Scopes), &t.Prefix, &t.CreatedAt, &t.LastUsedAt, &t.LastUsedFrom, &t.LastUsedAgent, pq.Array(&t.Lists)); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken revokes one of the person's own tokens at once, and writes it into their key history.
func (s *Store) DeleteToken(ctx context.Context, userID string, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var label, prefix string
	var scopes []string
	err = tx.QueryRowContext(ctx, `DELETE FROM api_tokens WHERE id=$1 AND user_id=$2 RETURNING label, prefix, scopes`, id, userID).Scan(&label, &prefix, pq.Array(&scopes))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := s.recordKeyEvent(ctx, tx, userID, id, label, prefix, scopes, "deleted"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("api key deleted", "user", userID, "key", id, "from", sourceOf(ctx).From)
	return nil
}

// listIDsArg is the list limit as the database wants it: NULL for no limit.
func listIDsArg(lists []string) any {
	if lists == nil {
		return nil
	}
	return pq.Array(lists)
}

// cleanKeyLists checks a key's list limit: nil is none; otherwise each list must be one the person can see, at most
// MaxKeyLists, and at least one (a key that reaches nothing is no use and probably a mistake).
func (s *Store) cleanKeyLists(ctx context.Context, userID string, in []string) ([]string, error) {
	if in == nil {
		return nil, nil
	}
	if len(in) == 0 || len(in) > MaxKeyLists {
		return nil, fmt.Errorf("%w: limit a key to between 1 and %d lists, or leave the limit out for all of them", ErrBadRequest, MaxKeyLists)
	}
	visible, err := s.APILists(ctx, userID)
	if err != nil {
		return nil, err
	}
	can := map[string]bool{}
	for _, l := range visible {
		can[l.ID] = true
	}
	out := []string{}
	seen := map[string]bool{}
	for _, id := range in {
		if !can[id] {
			return nil, fmt.Errorf("%w: you cannot limit a key to a list you cannot see (%s)", ErrBadRequest, id)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// RenameToken changes a key's name.
func (s *Store) RenameToken(ctx context.Context, userID string, id int64, label string) (APIToken, error) {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 60 {
		return APIToken{}, fmt.Errorf("%w: give the key a name of up to 60 characters", ErrBadRequest)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return APIToken{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var old string
	if err := tx.QueryRowContext(ctx, `SELECT label FROM api_tokens WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, userID).Scan(&old); errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNotFound
	} else if err != nil {
		return APIToken{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE api_tokens SET label=$2 WHERE id=$1`, id, label); err != nil {
		return APIToken{}, err
	}
	t, err := s.keyIn(ctx, tx, userID, id)
	if err != nil {
		return APIToken{}, err
	}
	if err := s.recordKeyEvent(ctx, tx, userID, id, label, t.Prefix, t.Scopes, "renamed"); err != nil {
		return APIToken{}, err
	}
	if err := tx.Commit(); err != nil {
		return APIToken{}, err
	}
	return t, nil
}

// RotateToken gives a key a new secret and ends the old one at once, keeping its name, access and lists. The new
// secret is returned once.
func (s *Store) RotateToken(ctx context.Context, userID string, id int64) (string, APIToken, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", APIToken{}, err
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", APIToken{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
UPDATE api_tokens SET token_hash=$3, prefix=$4, last_used_at=NULL, last_used_from='', last_used_agent=''
WHERE id=$1 AND user_id=$2`, id, userID, hashToken(token), token[:len(TokenPrefix)+8])
	if err != nil {
		return "", APIToken{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", APIToken{}, ErrNotFound
	}
	t, err := s.keyIn(ctx, tx, userID, id)
	if err != nil {
		return "", APIToken{}, err
	}
	if err := s.recordKeyEvent(ctx, tx, userID, id, t.Label, t.Prefix, t.Scopes, "rotated"); err != nil {
		return "", APIToken{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", APIToken{}, err
	}
	slog.Info("api key rotated", "user", userID, "key", id, "from", sourceOf(ctx).From)
	return token, t, nil
}

// keyIn reads one of a person's keys.
func (s *Store) keyIn(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID string, id int64) (APIToken, error) {
	var t APIToken
	err := q.QueryRowContext(ctx, `SELECT id, label, scopes, prefix, created_at, last_used_at, last_used_from, last_used_agent, list_ids::text[] FROM api_tokens WHERE id=$1 AND user_id=$2`, id, userID).
		Scan(&t.ID, &t.Label, pq.Array(&t.Scopes), &t.Prefix, &t.CreatedAt, &t.LastUsedAt, &t.LastUsedFrom, &t.LastUsedAgent, pq.Array(&t.Lists))
	if errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	return t, err
}
