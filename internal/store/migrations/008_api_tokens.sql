-- Personal capture tokens, for things that cannot use the browser's sign-in
-- cookie: the browser extension (and later a phone Shortcut). A token can only
-- list the person's lists and add tasks (see internal/api/capture.go); it
-- never reads their tasks. Only a SHA-256 of the token is stored, so a
-- database leak does not hand out working tokens.
CREATE TABLE api_tokens (
  id           bigserial PRIMARY KEY,
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,
  label        text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz
);
CREATE INDEX api_tokens_user ON api_tokens(user_id);
