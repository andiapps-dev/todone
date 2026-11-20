package store

import (
	"context"
	"time"

	"github.com/lib/pq"
)

// AdminUser is what an administrator sees about each person.
type AdminUser struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"displayName"`
	IsAdmin     bool       `json:"isAdmin"`
	Disabled    bool       `json:"disabled"`
	Groups      []string   `json:"groups"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	Sessions    int        `json:"sessions"`
	Devices     int        `json:"devices"` // devices with reminders turned on
	Lists       int        `json:"lists"`   // lists they own
}

func (s *Store) AdminUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id, u.username, u.display_name, u.is_admin, u.disabled, u.groups, u.last_login_at,
  (SELECT count(*) FROM sessions WHERE user_id=u.id AND expires_at > $1),
  (SELECT count(*) FROM push_subscriptions WHERE user_id=u.id),
  (SELECT count(*) FROM lists WHERE owner_id=u.id)
FROM users u ORDER BY u.username`, s.now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		var a AdminUser
		var last *time.Time
		if err := rows.Scan(&a.ID, &a.Username, &a.DisplayName, &a.IsAdmin, &a.Disabled, pq.Array(&a.Groups), &last, &a.Sessions, &a.Devices, &a.Lists); err != nil {
			return nil, err
		}
		a.LastLoginAt = last
		if a.Groups == nil {
			a.Groups = []string{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// RevokeUser blocks a person at once: they are signed out everywhere and stop
// receiving notifications, and cannot sign in again until restored. Their data
// and lists are left alone.
func (s *Store) RevokeUser(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE users SET disabled=true WHERE id=$1`, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id=$1`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// RestoreUser lifts a block. They still need to be in the LDAP group to sign in.
func (s *Store) RestoreUser(ctx context.Context, userID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET disabled=false WHERE id=$1`, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
