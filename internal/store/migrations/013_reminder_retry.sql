-- When to try again to send a reminder whose push failed. Failed sends used to be retried on every pass and abandoned
-- after five (about a minute), which lost the notification to any short outage.
ALTER TABLE reminder_state ADD COLUMN retry_at timestamptz;
