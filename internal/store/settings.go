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
	// The morning summary of what is due today (see DigestDue): when on, it is sent at DigestTime in TZ.
	DigestEnabled bool   `json:"digestEnabled"`
	DigestTime    string `json:"digestTime"` // "HH:MM"
	// Nagging: a reminder that went out and whose task is still open is sent again every NagMinutes, up to MaxNags
	// times (see nag.go). It is stored as NagOff so that a client that does not know the setting leaves it on.
	NagOff     bool `json:"nagOff"`
	NagMinutes int  `json:"nagMinutes"`
}

// DefaultSettings applies until a person changes something.
// DefaultDigestTime is when the morning summary goes out unless the person picks another time.
const DefaultDigestTime = "07:00"

var DefaultSettings = Settings{PushEnabled: true, SnoozeMinutes: 10, DigestEnabled: true, DigestTime: DefaultDigestTime, NagMinutes: DefaultNagMinutes}

func (s *Store) Settings(ctx context.Context, userID string) (Settings, error) {
	var st Settings
	err := s.db.QueryRowContext(ctx, `SELECT push_enabled, quiet_start, quiet_end, tz, snooze_minutes, digest_enabled, digest_time, nag_off, nag_minutes FROM user_settings WHERE user_id=$1`, userID).
		Scan(&st.PushEnabled, &st.QuietStart, &st.QuietEnd, &st.TZ, &st.SnoozeMinutes, &st.DigestEnabled, &st.DigestTime, &st.NagOff, &st.NagMinutes)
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
	if st.DigestTime != "" { // empty means the default time
		if _, err := recur.ParseClock(st.DigestTime); err != nil {
			return fmt.Errorf("%w: the daily summary time %v", ErrBadRequest, err)
		}
	}
	if st.SnoozeMinutes < 1 || st.SnoozeMinutes > 1440 {
		return fmt.Errorf("%w: snooze must be 1 to 1440 minutes", ErrBadRequest)
	}
	if st.NagMinutes != 0 && (st.NagMinutes < MinNagMinutes || st.NagMinutes > 1440) { // 0 means the default
		return fmt.Errorf("%w: repeat a reminder every %d to 1440 minutes", ErrBadRequest, MinNagMinutes)
	}
	return nil
}

func (s *Store) SaveSettings(ctx context.Context, userID string, st Settings) error {
	if err := ValidateSettings(st); err != nil {
		return err
	}
	if st.DigestTime == "" {
		st.DigestTime = DefaultDigestTime
	}
	if st.NagMinutes == 0 {
		st.NagMinutes = DefaultNagMinutes
	}
	var old string
	if err := s.db.QueryRowContext(ctx, `SELECT tz FROM user_settings WHERE user_id=$1`, userID).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if st.TZ != "" && st.TZ != old && !recur.ValidZone(st.TZ) {
		return fmt.Errorf("%w: unknown time zone", ErrBadRequest)
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO user_settings(user_id,push_enabled,quiet_start,quiet_end,tz,snooze_minutes,digest_enabled,digest_time,nag_off,nag_minutes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (user_id) DO UPDATE SET push_enabled=$2, quiet_start=$3, quiet_end=$4, tz=$5, snooze_minutes=$6, digest_enabled=$7, digest_time=$8, nag_off=$9, nag_minutes=$10`,
		userID, st.PushEnabled, st.QuietStart, st.QuietEnd, st.TZ, st.SnoozeMinutes, st.DigestEnabled, st.DigestTime, st.NagOff, st.NagMinutes); err != nil {
		return err
	}
	// A changed zone moves reminders that follow the person to it.
	if st.TZ != "" && st.TZ != old {
		return s.rebaseFollowing(ctx, userID, st.TZ, time.Now())
	}
	return nil
}
