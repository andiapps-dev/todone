-- A password change or reset ends the person's API keys and connection codes, and says so in the key history.
ALTER TABLE api_key_events DROP CONSTRAINT api_key_events_event_check;
ALTER TABLE api_key_events ADD CONSTRAINT api_key_events_event_check
  CHECK (event IN ('created', 'first_used', 'deleted', 'revoked_by_admin', 'renamed', 'rotated', 'password_changed'));
