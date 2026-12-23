-- Takes back 000203. An errand that is asking is one whose owner may
-- take it back, as before.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_errands DROP COLUMN start_over;
DROP TABLE cowork_errand_pages;
DROP FUNCTION cowork_errand_let_recorded();
DELETE FROM cowork_errand_events WHERE let_page IS NOT NULL;
ALTER TABLE cowork_errand_events
    DROP COLUMN let_page,
    DROP COLUMN let_opens,
    DROP COLUMN let_readers;
DROP TABLE cowork_errand_answers;
DROP TABLE cowork_errand_questions;
