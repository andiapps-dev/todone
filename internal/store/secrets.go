package store

import (
	"context"
	"database/sql"
	"errors"
)

// ServerSecret returns the secret kept under name, making and keeping it first if there is none. Two servers starting
// at once end up with the same value: the first to insert wins and both read it back.
func (s *Store) ServerSecret(ctx context.Context, name string, make func() (string, error)) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM server_secrets WHERE name=$1`, name).Scan(&v)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	nv, err := make()
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO server_secrets(name, value) VALUES($1,$2) ON CONFLICT DO NOTHING`, name, nv); err != nil {
		return "", err
	}
	err = s.db.QueryRowContext(ctx, `SELECT value FROM server_secrets WHERE name=$1`, name).Scan(&v)
	return v, err
}
