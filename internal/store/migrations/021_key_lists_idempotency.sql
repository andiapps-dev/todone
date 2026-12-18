-- Keys limited to some lists, a retry ledger, and two more things that can happen to a key.
--
-- list_ids: NULL is every list the person can see (what keys always were); an array limits the key to those lists.
ALTER TABLE api_tokens ADD COLUMN list_ids uuid[];

-- The Idempotency-Key header: what was asked under a key, so the same key with a different request can be refused
-- instead of quietly answering with the first one. Kept a day; the thing it made is found by its own id.
CREATE TABLE idempotency_keys (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  route      text NOT NULL,
  key        text NOT NULL,
  body_hash  bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, route, key)
);

ALTER TABLE api_key_events DROP CONSTRAINT api_key_events_event_check;
ALTER TABLE api_key_events ADD CONSTRAINT api_key_events_event_check
  CHECK (event IN ('created', 'first_used', 'deleted', 'revoked_by_admin', 'renamed', 'rotated'));
