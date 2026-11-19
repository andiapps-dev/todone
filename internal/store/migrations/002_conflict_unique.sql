-- A retried push (lost response) replays a losing write; it must not record
-- the same conflict again.
CREATE UNIQUE INDEX conflicts_once ON conflicts(entity_type, entity_id, field, loser_stamp);
