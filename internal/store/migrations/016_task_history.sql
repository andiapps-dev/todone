-- Task history: one row for each field of a task that actually changed, with who did it and what it was before.
-- It is written in the same transaction as the change (store.pushList), is never synced to devices (it is read when
-- someone opens History), and is removed after a year or when the task is emptied from the Trash.
CREATE TABLE task_history (
  id          bigserial PRIMARY KEY,
  list_id     uuid NOT NULL REFERENCES lists(id) ON DELETE CASCADE,
  task_id     uuid NOT NULL,
  user_id     uuid REFERENCES users(id) ON DELETE SET NULL,
  field       text NOT NULL,            -- a task field, or 'created', 'moved' or 'ticked'
  old_value   jsonb,
  new_value   jsonb,
  made_at     timestamptz NOT NULL,     -- when the person did it
  received_at timestamptz NOT NULL      -- when the server heard of it
);
CREATE INDEX task_history_task ON task_history (task_id, made_at DESC, id DESC);
CREATE INDEX task_history_age ON task_history (received_at);
