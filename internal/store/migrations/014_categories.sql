-- A list's categories are a new shared entity type, stored like tasks (no owner_id: they belong to the list).
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_type_check;
ALTER TABLE entities ADD CONSTRAINT entities_type_check CHECK (type IN ('list', 'task', 'reminder', 'listpref', 'category'));
