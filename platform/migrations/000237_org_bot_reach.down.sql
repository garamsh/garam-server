SET LOCAL lock_timeout = '5s';
DROP TABLE audit_bot_reach_changes;

ALTER TABLE orgs
    DROP COLUMN bot_internet,
    DROP COLUMN bot_hosts;
