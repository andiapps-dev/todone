-- A file attached to a task is a new shared entity type, stored like tasks (no owner_id: it belongs to the list). Only the row
-- is here; the bytes are kept on disk (ATTACHMENTS_DIR).
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_type_check;
ALTER TABLE entities ADD CONSTRAINT entities_type_check CHECK (type IN ('list', 'task', 'reminder', 'listpref', 'category', 'attachment'));
