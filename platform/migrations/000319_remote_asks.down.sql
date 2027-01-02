SET LOCAL lock_timeout = '5s';
ALTER TABLE remote_approvals DROP COLUMN for_session;
DROP TABLE remote_asks;
