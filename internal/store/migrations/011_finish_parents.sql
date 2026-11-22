-- A task whose subtasks are all done is done itself. The app has finished the parent when its last subtask is ticked
-- since 1.2.0; before that a parent stayed open, so some tasks are still open with every subtask done (their progress
-- ring showed full but not finished). This repairs what exists, once, at the server so every device sees the same.
--
--  * only tasks that are not deleted, have at least one subtask that is not deleted, and have every such subtask done;
--  * repeating tasks are left alone (finishing one moves it on to its next date instead);
--  * repaired bottom-up, so a grandparent whose only open child was such a parent is repaired too;
--  * the change is stamped by the server and carries no author, so nobody is told "someone finished a task";
--  * each touched list's version moves on once, and the changed rows take it, so devices pull them.
DO $$
DECLARE
  stamp text := lpad(to_hex((extract(epoch FROM clock_timestamp()) * 1000)::bigint), 13, '0') || '-0000-srv';
  fixed uuid[] := '{}';
  step  uuid[];
BEGIN
  -- Wait for any push in flight and hold new ones off while this runs (a push locks its list row, which this conflicts with).
  LOCK TABLE lists IN EXCLUSIVE MODE;
  LOOP
    WITH live AS (
      SELECT id,
             NULLIF(fields->'parent_id'->>'value', '') AS parent,
             COALESCE((fields->'completed'->>'value')::boolean, false) AS done,
             COALESCE(fields->'repeat'->>'value', '') AS rep
      FROM entities
      WHERE type = 'task' AND NOT COALESCE((fields->'deleted'->>'value')::boolean, false)
    ),
    kids AS (
      SELECT parent, count(*) AS n, count(*) FILTER (WHERE done) AS d
      FROM live WHERE parent IS NOT NULL GROUP BY parent
    ),
    todo AS (
      SELECT p.id FROM live p JOIN kids k ON k.parent = p.id::text
      WHERE NOT p.done AND k.d = k.n AND p.rep = ''
    ),
    upd AS (
      UPDATE entities e
         SET fields = jsonb_set(e.fields, '{completed}', jsonb_build_object('value', true, 'stamp', stamp))
        FROM todo
       WHERE e.type = 'task' AND e.id = todo.id
      RETURNING e.id
    )
    SELECT array_agg(id) INTO step FROM upd;
    EXIT WHEN step IS NULL;
    fixed := fixed || step;
  END LOOP;

  IF cardinality(fixed) > 0 THEN
    WITH bumped AS (
      UPDATE lists l SET version = l.version + 1
       WHERE l.id IN (SELECT DISTINCT list_id FROM entities WHERE type = 'task' AND id = ANY(fixed))
      RETURNING l.id, l.version
    )
    UPDATE entities e SET rev = b.version
      FROM bumped b
     WHERE e.list_id = b.id AND e.type = 'task' AND e.id = ANY(fixed);
  END IF;
END $$;
