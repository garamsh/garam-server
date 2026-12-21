-- The rows cannot be restored: garam kept only the hash of a secret it
-- handed out once. The tables are unchanged, so there is no structure to
-- put back, and a previous release issues each credential again.
SELECT 1;
