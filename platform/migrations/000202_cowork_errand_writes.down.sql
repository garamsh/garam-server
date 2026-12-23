-- Takes back 000202. An errand that ended with its task returned is one
-- whose task went to another, as the reasons before have it.
SET LOCAL lock_timeout = '5s';

UPDATE cowork_errands SET over_why = 'reassigned' WHERE over_why = 'returned';

ALTER TABLE cowork_errands
    DROP CONSTRAINT cowork_errands_over_why_check,
    ADD CONSTRAINT cowork_errands_over_why_check CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left', 'device_gone', 'unreadable'));

ALTER TABLE cowork_comments DROP COLUMN errand_id;
ALTER TABLE cowork_changes DROP COLUMN errand_id;
ALTER TABLE cowork_task_moves DROP COLUMN errand_id;
DROP INDEX cowork_errands_bot;
DROP TABLE cowork_errand_reads;
