-- Who sent each attached file's bytes. A file is kept by its content, so without this anyone who had ever seen a file's hash (a
-- member since removed, say) could attach it again and be served it. A row may name a file only if its author sent the bytes or
-- already shares a list that has the file.
CREATE TABLE IF NOT EXISTS blob_uploads (
  sha     text        NOT NULL,
  user_id uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (sha, user_id)
);
