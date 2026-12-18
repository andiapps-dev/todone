-- An audit trail for API keys. Each key remembers where and with what it was last used, and every key's life is
-- written down as events a person can read: made, first used, deleted, and ended by an administrator. The key row
-- is gone after a delete, so an event keeps the label, the start of the secret and the access the key had.
ALTER TABLE api_tokens
  ADD COLUMN last_used_from  text NOT NULL DEFAULT '',
  ADD COLUMN last_used_agent text NOT NULL DEFAULT '';

CREATE TABLE api_key_events (
  id         bigserial PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key_id     bigint NOT NULL,
  key_label  text NOT NULL,
  key_prefix text NOT NULL,
  scopes     text[] NOT NULL DEFAULT '{}',
  event      text NOT NULL CHECK (event IN ('created', 'first_used', 'deleted', 'revoked_by_admin')),
  from_addr  text NOT NULL DEFAULT '',
  agent      text NOT NULL DEFAULT '',
  at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_key_events_user ON api_key_events(user_id, id DESC);
