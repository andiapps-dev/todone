-- A third way to be on someone else's list: an operator acts on the tasks that are already there (ticks them off,
-- assigns them, sets dates, edits notes) but cannot add, delete, rename, move or reorder them. What an operator may
-- write is decided in code (merge.OperatorTaskFields), not here; this only lets the role be stored.
ALTER TABLE list_members DROP CONSTRAINT IF EXISTS list_members_role_check;
ALTER TABLE list_members ADD CONSTRAINT list_members_role_check CHECK (role IN ('editor', 'operator', 'viewer'));
