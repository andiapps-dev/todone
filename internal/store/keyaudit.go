package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode"

	"github.com/lib/pq"
)

// Where a request came from, for the audit trail of API keys. The address is whatever the proxies in front of the app
// report (X-Forwarded-For, else the connection's own): a client can add to that header, so it is a lead for a person
// reading their own history, never something to decide access by.
type Source struct{ From, Agent string }

type sourceKey struct{}

// WithSource says where a request came from; KeyUser, CreateToken, DeleteToken and RevokeUser record it.
func WithSource(ctx context.Context, from, agent string) context.Context {
	return context.WithValue(ctx, sourceKey{}, Source{From: tidy(from, 200), Agent: tidy(agent, 200)})
}

func sourceOf(ctx context.Context) Source {
	s, _ := ctx.Value(sourceKey{}).(Source)
	return s
}

// tidy keeps text a person can read: no control characters (a log line or a page must not be bent by what a client
// sends), at most max characters.
func tidy(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return strings.TrimSpace(s)
}

// KeyEventsKept is how many events one person keeps; older ones are dropped as new ones come.
const KeyEventsKept = 200

// KeyEvent is one thing that happened to one of a person's keys.
type KeyEvent struct {
	ID        int64     `json:"id"`
	Event     string    `json:"event"` // created, first_used, renamed, rotated, deleted, revoked_by_admin, password_changed
	KeyID     int64     `json:"keyId"`
	KeyLabel  string    `json:"keyLabel"`
	KeyPrefix string    `json:"keyPrefix"`
	Scopes    []string  `json:"scopes"`
	From      string    `json:"from"`
	Agent     string    `json:"agent"`
	At        time.Time `json:"at"`
}

// txExec is a transaction or the database: where an event is written.
type txExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// recordKeyEvent writes one event for a key, from where the request came, and trims the person's history.
func (s *Store) recordKeyEvent(ctx context.Context, q txExec, userID string, keyID int64, label, prefix string, scopes []string, event string) error {
	src := sourceOf(ctx)
	if _, err := q.ExecContext(ctx, `
INSERT INTO api_key_events(user_id, key_id, key_label, key_prefix, scopes, event, from_addr, agent, at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, userID, keyID, label, prefix, pq.Array(scopes), event, src.From, src.Agent, s.now()); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `
DELETE FROM api_key_events WHERE user_id=$1 AND id < (SELECT id FROM api_key_events WHERE user_id=$1 ORDER BY id DESC OFFSET $2 LIMIT 1)`,
		userID, KeyEventsKept-1)
	return err
}

// KeyEvents is a person's key history, newest first.
func (s *Store) KeyEvents(ctx context.Context, userID string, limit int) ([]KeyEvent, error) {
	if limit < 1 || limit > KeyEventsKept {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, event, key_id, key_label, key_prefix, scopes, from_addr, agent, at
FROM api_key_events WHERE user_id=$1 ORDER BY id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KeyEvent{}
	for rows.Next() {
		var e KeyEvent
		if err := rows.Scan(&e.ID, &e.Event, &e.KeyID, &e.KeyLabel, &e.KeyPrefix, pq.Array(&e.Scopes), &e.From, &e.Agent, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
