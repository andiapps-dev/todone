-- App-issued login sessions. Authelia's own tokens are short-lived (1h access,
-- 90m refresh); a PWA that logged the family out every 90 minutes would be
-- unusable, so the app signs people in once via Authelia and then keeps its
-- own long-lived, revocable session.
--
-- Only a SHA-256 of the cookie value is stored, so a database leak does not
-- hand out working sessions.
CREATE TABLE sessions (
  token_hash bytea PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  last_seen  timestamptz NOT NULL DEFAULT now(),
  user_agent text NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_expiry ON sessions(expires_at);
