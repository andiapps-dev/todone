-- Nagging: a reminder that was announced and whose task is still open is announced again a little later, a few times,
-- until the task is done. On by default for everyone. The switch is stored inverted (nag_off) so a settings save from
-- an older, cached copy of the app that does not know about it leaves nagging on instead of silently turning it off.
ALTER TABLE user_settings ADD COLUMN nag_off     boolean NOT NULL DEFAULT false;
ALTER TABLE user_settings ADD COLUMN nag_minutes int     NOT NULL DEFAULT 60;

-- The series of repeats for one reminder. nag_for is the occurrence it belongs to (the time that was announced), so a
-- repeating reminder that has already moved on to its next time keeps nagging about the one that fired. nag_next_at
-- NULL means no series is running.
ALTER TABLE reminder_state ADD COLUMN nag_for        text;
ALTER TABLE reminder_state ADD COLUMN nag_count      int NOT NULL DEFAULT 0;
ALTER TABLE reminder_state ADD COLUMN nag_started_at timestamptz;
ALTER TABLE reminder_state ADD COLUMN nag_next_at    timestamptz;
