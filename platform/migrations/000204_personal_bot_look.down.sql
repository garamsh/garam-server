SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_errands DROP COLUMN bot_look;
ALTER TABLE personal_bots DROP COLUMN look;
