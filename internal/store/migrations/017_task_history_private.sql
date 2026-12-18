-- Reminders belong to one person, so what happened to them is in that person's history of the task and nobody else's.
-- NULL (every entry about the task itself) is for anyone who can see the list.
ALTER TABLE task_history ADD COLUMN private_to uuid REFERENCES users(id) ON DELETE CASCADE;
