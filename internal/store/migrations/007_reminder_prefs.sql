-- Repeating reminders: remember the day of month a monthly series is anchored
-- to (so "the 31st" does not drift to the 28th) and the time the series was last
-- moved to, to notice when the person has edited it since.
ALTER TABLE reminder_state ADD COLUMN anchor_day int NOT NULL DEFAULT 0;
ALTER TABLE reminder_state ADD COLUMN advanced_to text;

-- Per-person notification preferences.
CREATE TABLE user_settings (
  user_id        uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  push_enabled   boolean NOT NULL DEFAULT true,
  quiet_start    text NOT NULL DEFAULT '',
  quiet_end      text NOT NULL DEFAULT '',
  tz             text NOT NULL DEFAULT '',
  snooze_minutes int NOT NULL DEFAULT 10 CHECK (snooze_minutes BETWEEN 1 AND 1440)
);
