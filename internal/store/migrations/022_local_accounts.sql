-- Local accounts: people who sign in to ToDone itself with a password, with no identity provider.
--
-- password_hash is NULL for everyone who signs in through OIDC, and for a local person who has not yet chosen a
-- password (an invited person). local is true for accounts ToDone owns; their sub is "local:<username>".
ALTER TABLE users ADD COLUMN password_hash text;
ALTER TABLE users ADD COLUMN password_changed_at timestamptz;
ALTER TABLE users ADD COLUMN local boolean NOT NULL DEFAULT false;

-- One-time links an admin hands to a person ("set your password"), and the first-run setup link the server prints.
-- Only the hash of the secret is kept, a link works once, and it stops working at expires_at.
CREATE TABLE account_links (
  token_hash bytea PRIMARY KEY,
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind       text NOT NULL CHECK (kind IN ('invite', 'reset')),
  created_by uuid REFERENCES users(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  used_at    timestamptz
);
CREATE INDEX account_links_user ON account_links(user_id);
