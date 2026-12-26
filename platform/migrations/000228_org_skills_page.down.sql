-- The skills' page becomes an ordinary top page and keeps everything
-- under it: no text a member wrote is deleted. Migrating up again, the
-- first skill made afterwards makes a new skills' page.
SET LOCAL lock_timeout = '5s';

UPDATE cowork_nodes SET reserved = NULL WHERE reserved = 'skills';
ALTER TABLE cowork_nodes DROP CONSTRAINT cowork_nodes_reserved_check,
    ADD CONSTRAINT cowork_nodes_reserved_check CHECK (reserved IN ('memory'));
