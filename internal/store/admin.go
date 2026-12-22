package store

import (
	"context"
	"sort"
	"strings"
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
	CreatedAt   time.Time  `json:"createdAt"`
	// LastSeenAt is the latest request any of their sessions made (to within an hour: it is the session's sliding
	// expiry clock), so it also covers a person whose session has since expired. Nil if they never signed in here.
	LastSeenAt *time.Time `json:"lastSeenAt"`
	// NotificationsOn is their own switch for notifications; with Devices == 0 nothing can actually reach them.
	NotificationsOn bool `json:"notificationsOn"`
	// Platforms names what their current sessions run on ("Android · Chrome"), one entry per kind.
	Platforms []string `json:"platforms"`
	// Tokens is how many connected apps (the extension, the Android app, a script) hold a token for them.
	Tokens int `json:"tokens"`
	// Local is an account ToDone itself keeps (it has a password here, and an admin can give it a link to set one);
	// HasPassword is false for such a person until they have used their first link.
	Local       bool `json:"local"`
	HasPassword bool `json:"hasPassword"`
	// Files and FileBytes are the attached files they added that are still on a task (the size is what the server keeps).
	Files     int   `json:"files"`
	FileBytes int64 `json:"fileBytes"`
}

func (s *Store) AdminUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id, u.username, u.display_name, u.is_admin, u.disabled, u.groups, u.last_login_at,
  (SELECT count(*) FROM sessions WHERE user_id=u.id AND expires_at > $1),
  (SELECT count(*) FROM push_subscriptions WHERE user_id=u.id),
  (SELECT count(*) FROM lists WHERE owner_id=u.id),
  u.created_at,
  (SELECT max(last_seen) FROM sessions WHERE user_id=u.id),
  COALESCE((SELECT push_enabled FROM user_settings WHERE user_id=u.id), true),
  COALESCE((SELECT array_agg(user_agent) FROM sessions WHERE user_id=u.id AND expires_at > $1), '{}'),
  (SELECT count(*) FROM api_tokens WHERE user_id=u.id),
  u.local, u.password_hash IS NOT NULL,
  (SELECT count(*) FROM entities e WHERE e.type='attachment' AND e.fields->'sha256'->>'by'=u.id::text AND e.fields->'deleted'->>'value' IS DISTINCT FROM 'true'),
  (SELECT COALESCE(sum((e.fields->'size'->>'value')::bigint), 0) FROM entities e WHERE e.type='attachment' AND e.fields->'sha256'->>'by'=u.id::text AND e.fields->'deleted'->>'value' IS DISTINCT FROM 'true')
FROM users u ORDER BY u.username`, s.now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		var a AdminUser
		var last, seen *time.Time
		var agents []string
		if err := rows.Scan(&a.ID, &a.Username, &a.DisplayName, &a.IsAdmin, &a.Disabled, pq.Array(&a.Groups), &last, &a.Sessions, &a.Devices, &a.Lists,
			&a.CreatedAt, &seen, &a.NotificationsOn, pq.Array(&agents), &a.Tokens, &a.Local, &a.HasPassword, &a.Files, &a.FileBytes); err != nil {
			return nil, err
		}
		a.LastLoginAt = last
		a.LastSeenAt = seen
		a.Platforms = platformsOf(agents)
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
	// Two admins blocking each other at once must not leave a local server with nobody to administer it: lock the
	// local admins, and refuse if blocking this one would leave none who are not blocked.
	var isLocalAdmin bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND local AND is_admin AND NOT disabled)`, userID).Scan(&isLocalAdmin); err != nil {
		return err
	}
	if isLocalAdmin {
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
	// A setup or reset link given out before the block must not work again when they are unblocked: whoever holds it
	// has been refused once, and the admin who unblocks them can send a new one.
	if _, err := tx.ExecContext(ctx, `UPDATE account_links SET used_at=now() WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
		return err
	}
	// each key's end is written into the person's key history before the keys go
	src := sourceOf(ctx)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO api_key_events(user_id, key_id, key_label, key_prefix, scopes, event, from_addr, agent, at)
SELECT user_id, id, label, prefix, scopes, 'revoked_by_admin', $2, $3, $4 FROM api_tokens WHERE user_id=$1`, userID, src.From, src.Agent, s.now()); err != nil {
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

// platformsOf turns the browsers' User-Agent strings of someone's sessions into short, distinct, sorted labels such as
// "Android · Chrome" or "iPhone · Safari". Only what an administrator needs to tell a phone from a computer; it is
// not a parser for every agent there is.
func platformsOf(agents []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, ua := range agents {
		l := platformOf(ua)
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

func platformOf(ua string) string {
	has := func(subs ...string) bool {
		for _, x := range subs {
			if strings.Contains(ua, x) {
				return true
			}
		}
		return false
	}
	var os, browser string
	switch {
	case has("Android"):
		os = "Android"
	case has("iPhone"):
		os = "iPhone"
	case has("iPad"):
		os = "iPad"
	case has("Windows"):
		os = "Windows"
	case has("Macintosh", "Mac OS"):
		os = "Mac"
	case has("CrOS"):
		os = "Chromebook"
	case has("Linux"):
		os = "Linux"
	}
	switch {
	case has("Edg/", "EdgA/", "EdgiOS/"):
		browser = "Edge"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("SamsungBrowser/"):
		browser = "Samsung Internet"
	case has("Chrome/", "CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	switch {
	case os != "" && browser != "":
		return os + " · " + browser
	case os != "":
		return os
	case browser != "":
		return browser
	}
	return "Unknown"
}
