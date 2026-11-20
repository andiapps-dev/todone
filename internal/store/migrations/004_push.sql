-- Web Push registrations: one row per browser/device that turned on reminders.
-- The endpoint URL is unique to a browser install, so signing in on the same
-- device as someone else moves the registration to the new person.
CREATE TABLE push_subscriptions (
  id         bigserial PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  endpoint   text NOT NULL UNIQUE,
  p256dh     text NOT NULL,
  auth       text NOT NULL,
  label      text NOT NULL DEFAULT '',
  user_agent text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  last_ok_at timestamptz
);
CREATE INDEX push_subscriptions_user ON push_subscriptions(user_id);

-- Which reminder time has already been announced, so each is sent once. A
-- reminder whose time is edited (or snoozed) differs from fired_for and is
-- announced again. attempts counts delivery failures for the current time so a
-- dead push service cannot cause an endless retry loop.
CREATE TABLE reminder_state (
  reminder_id uuid PRIMARY KEY,
  fired_for   text,
  fired_at    timestamptz,
  attempt_for text,
  attempts    int NOT NULL DEFAULT 0
);
