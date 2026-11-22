-- A morning summary of what is due today: on by default, at 07:00 in the person's own time zone.
ALTER TABLE user_settings ADD COLUMN digest_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE user_settings ADD COLUMN digest_time    text    NOT NULL DEFAULT '07:00';

-- The local day each person's summary was last handled for, so it goes out once a day and never twice.
CREATE TABLE digest_state (
  user_id  uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  sent_for text NOT NULL
);
