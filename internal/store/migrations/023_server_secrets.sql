-- Secrets the server makes for itself on first start (today: the Web Push identity of a self-hosted instance), so a
-- new install needs no key to be generated and pasted by hand. An instance given its keys in the environment never uses this.
CREATE TABLE server_secrets (
  name       text PRIMARY KEY,
  value      text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
