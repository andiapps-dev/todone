package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"todone-web-api/internal/merge"
)

// ShareSettings say where something shared to ToDone goes (from the phone's share sheet or the browser
// extension). With a ListID and Ask false it is saved there at once; with Ask true, or no list, the person is
// asked which list.
type ShareSettings struct {
	ListID string `json:"listId"` // "" = none chosen
	Ask    bool   `json:"ask"`
}

// ShareSettings returns what the person chose. A list they can no longer save to (deleted, or they were removed
// from it or are now only a viewer) reads as not chosen, so nothing is ever saved somewhere they cannot see.
func (s *Store) ShareSettings(ctx context.Context, userID string) (ShareSettings, error) {
	var list sql.NullString
	var ask bool
	err := s.db.QueryRowContext(ctx, `SELECT share_list::text, share_ask FROM user_settings WHERE user_id=$1`, userID).Scan(&list, &ask)
	if errors.Is(err, sql.ErrNoRows) {
		return ShareSettings{}, nil
	}
	if err != nil {
		return ShareSettings{}, err
	}
	out := ShareSettings{Ask: ask}
	if list.Valid {
		ts, err := s.CaptureTargets(ctx, userID)
		if err != nil {
			return ShareSettings{}, err
		}
		for _, t := range ts {
			if t.ID == list.String {
				out.ListID = t.ID
			}
		}
	}
	return out, nil
}

// SaveShareSettings stores the choice. The list must be one the person can add to (they own it or may edit it).
func (s *Store) SaveShareSettings(ctx context.Context, userID string, in ShareSettings) error {
	var list any // NULL when none is chosen
	if in.ListID != "" {
		if !merge.ValidID(in.ListID) {
			return fmt.Errorf("%w: bad list id", ErrBadRequest)
		}
		ts, err := s.CaptureTargets(ctx, userID)
		if err != nil {
			return err
		}
		ok := false
		for _, t := range ts {
			ok = ok || t.ID == in.ListID
		}
		if !ok {
			return fmt.Errorf("%w: choose a list you can add to", ErrBadRequest)
		}
		list = in.ListID
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO user_settings(user_id, share_list, share_ask) VALUES($1,$2,$3)
ON CONFLICT (user_id) DO UPDATE SET share_list=$2, share_ask=$3`, userID, list, in.Ask)
	return err
}

// MemberRole is a person's role on a list: "owner", "editor", "operator", "viewer", or "" when they are not on it (or it does
// not exist).
func (s *Store) MemberRole(ctx context.Context, listID, userID string) (string, error) {
	r, err := listRole(ctx, s.db, listID, userID)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return r, err
}

// ListName is a list's current name ("" if it has none or does not exist).
func (s *Store) ListName(ctx context.Context, listID string) string { return s.listName(ctx, listID) }
