package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"todone-web-api/internal/recur"
)

// Settings are one person's notification preferences.
type Settings struct {
	PushEnabled   bool   `json:"pushEnabled"`
	QuietStart    string `json:"quietStart"` // "HH:MM" or "" (no quiet hours)
	QuietEnd      string `json:"quietEnd"`
	TZ            string `json:"tz"` // IANA zone the quiet hours are in
	SnoozeMinutes int    `json:"snoozeMinutes"`
}

// DefaultSettings applies until a person changes something.
var DefaultSettings = Settings{PushEnabled: true, SnoozeMinutes: 10}

func (s *Store) Settings(ctx context.Context, userID string) (Settings, error) {
	var st Settings
	err := s.db.QueryRowContext(ctx, `SELECT push_enabled, quiet_start, quiet_end, tz, snooze_minutes FROM user_settings WHERE user_id=$1`, userID).
		Scan(&st.PushEnabled, &st.QuietStart, &st.QuietEnd, &st.TZ, &st.SnoozeMinutes)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSettings, nil
	}
	return st, err
}

// ValidateSettings checks a change before it is saved.
func ValidateSettings(st Settings) error {
	if (st.QuietStart == "") != (st.QuietEnd == "") {
		return fmt.Errorf("%w: quiet hours need both a start and an end", ErrBadRequest)
	}
	for _, c := range []string{st.QuietStart, st.QuietEnd} {
		if c == "" {
			continue
		}
		if _, err := recur.ParseClock(c); err != nil {
			return fmt.Errorf("%w: quiet hours %v", ErrBadRequest, err)
		}
	}
	if st.QuietStart != "" && st.QuietStart == st.QuietEnd {
		return fmt.Errorf("%w: quiet hours start and end are the same", ErrBadRequest)
	}
	if st.TZ != "" && len(st.TZ) > 64 {
		return fmt.Errorf("%w: unknown time zone", ErrBadRequest)
	}
	if st.SnoozeMinutes < 1 || st.SnoozeMinutes > 1440 {
		return fmt.Errorf("%w: snooze must be 1 to 1440 minutes", ErrBadRequest)
	}
	return nil
}

func (s *Store) SaveSettings(ctx context.Context, userID string, st Settings) error {
	if err := ValidateSettings(st); err != nil {
		return err
	}
	var old string
	if err := s.db.QueryRowContext(ctx, `SELECT tz FROM user_settings WHERE user_id=$1`, userID).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO user_settings(user_id,push_enabled,quiet_start,quiet_end,tz,snooze_minutes) VALUES($1,$2,$3,$4,$5,$6)
ON CONFLICT (user_id) DO UPDATE SET push_enabled=$2, quiet_start=$3, quiet_end=$4, tz=$5, snooze_minutes=$6`,
		userID, st.PushEnabled, st.QuietStart, st.QuietEnd, st.TZ, st.SnoozeMinutes); err != nil {
		return err
	}
	// A changed zone moves reminders that follow the person to it.
	if st.TZ != "" && st.TZ != old && recur.ValidZone(st.TZ) {
		return s.rebaseFollowing(ctx, userID, st.TZ, time.Now())
	}
	return nil
}
