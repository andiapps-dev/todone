-- A small picture a person chooses for themselves, shown where their initial is. Stored as the JPEG the app made
-- (a few KB); avatar_at is when it last changed, and is what lets devices notice and fetch the new one.
ALTER TABLE users ADD COLUMN avatar bytea, ADD COLUMN avatar_at timestamptz;
