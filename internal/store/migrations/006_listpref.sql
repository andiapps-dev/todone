-- Per-person list settings (pin, archive, colour, icon, how finished tasks show)
-- are a new personal entity type, stored like reminders (owner_id set).
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_type_check;
ALTER TABLE entities ADD CONSTRAINT entities_type_check CHECK (type IN ('list', 'task', 'reminder', 'listpref'));
