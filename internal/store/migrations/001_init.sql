-- Users come from Authelia (OIDC); `sub` is the stable subject claim.
CREATE TABLE users (
  id           uuid PRIMARY KEY,
  sub          text NOT NULL UNIQUE,
  username     text NOT NULL UNIQUE,
  display_name text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now()
);

-- Ownership lives here, separately from membership (REQUIREMENTS B). The
-- list's *name* is a synced field and lives in `entities` like everything else.
-- `version` is the per-list change counter that makes incremental sync safe:
-- writers lock this row, so versions are gap-free in commit order.
CREATE TABLE lists (
  id         uuid PRIMARY KEY,
  owner_id   uuid NOT NULL REFERENCES users(id),
  version    bigint NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE list_members (
  list_id uuid NOT NULL REFERENCES lists(id) ON DELETE CASCADE,
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role    text NOT NULL CHECK (role IN ('editor', 'viewer')),
  PRIMARY KEY (list_id, user_id)
);
CREATE INDEX list_members_user ON list_members(user_id);

-- Every synced thing (list name, task, subtask, reminder) is a row here whose
-- `fields` is {field: {value, stamp}} -- one last-writer-wins register per field.
CREATE TABLE entities (
  type     text   NOT NULL CHECK (type IN ('list', 'task', 'reminder')),
  id       uuid   NOT NULL,
  list_id  uuid   NOT NULL REFERENCES lists(id) ON DELETE CASCADE,
  -- Only set for reminders: they belong to the user who set them.
  owner_id uuid   REFERENCES users(id) ON DELETE CASCADE,
  fields   jsonb  NOT NULL,
  -- The list version at which this row last changed; pull returns rev > cursor.
  rev      bigint NOT NULL,
  PRIMARY KEY (type, id)
);
CREATE INDEX entities_pull ON entities(list_id, rev);

-- A write that lost to a concurrent write from another device. Kept so the
-- person who made it can be told instead of their edit vanishing.
CREATE TABLE conflicts (
  id           bigserial PRIMARY KEY,
  list_id      uuid NOT NULL REFERENCES lists(id) ON DELETE CASCADE,
  entity_type  text NOT NULL,
  entity_id    uuid NOT NULL,
  field        text NOT NULL,
  loser_user   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  loser_value  jsonb NOT NULL,
  loser_stamp  text NOT NULL,
  winner_value jsonb NOT NULL,
  winner_stamp text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  dismissed_at timestamptz
);
CREATE INDEX conflicts_user ON conflicts(loser_user) WHERE dismissed_at IS NULL;
