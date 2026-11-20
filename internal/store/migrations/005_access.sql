-- Who may use the app, as decided by Authelia's LDAP groups. Groups and the
-- admin flag are refreshed on every sign-in; `disabled` is an admin's own block
-- that holds even if the person is still in the LDAP group.
ALTER TABLE users
  ADD COLUMN groups        text[]      NOT NULL DEFAULT '{}',
  ADD COLUMN is_admin      boolean     NOT NULL DEFAULT false,
  ADD COLUMN disabled      boolean     NOT NULL DEFAULT false,
  ADD COLUMN last_login_at timestamptz;
