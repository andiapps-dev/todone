-- A third way to be on someone else's list: a helper acts on the tasks that are already there (ticks them off, assigns
-- them, sets dates, edits notes) but cannot add, delete, rename, move or reorder them. What a helper may write is decided
-- in code (merge.HelperTaskFields), not here; this only lets the role be stored.
--
-- The role was briefly called 'operator' while it was being built and tried out on dev, before it was ever released.
-- Anyone who has it under that name is moved to 'helper' first (the old rule has to go before a row can change, and the
-- new one cannot be added while an old value is left), so a database that already ran the earlier version of this
-- migration comes out right, and so does a new one.
ALTER TABLE list_members DROP CONSTRAINT IF EXISTS list_members_role_check;
UPDATE list_members SET role = 'helper' WHERE role = 'operator';
ALTER TABLE list_members ADD CONSTRAINT list_members_role_check CHECK (role IN ('editor', 'helper', 'viewer'));
