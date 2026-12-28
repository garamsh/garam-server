SET LOCAL lock_timeout = '5s';

-- A build without the column says no kind, as a row added before it.
ALTER TABLE remote_approvals DROP COLUMN adds;
