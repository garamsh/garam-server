-- Takes back 000203. An errand that is asking is one whose owner may
-- take it back, as before.
SET LOCAL lock_timeout = '5s';

-- In the order a question and its answer take them.
LOCK TABLE cowork_nodes, cowork_errands, cowork_errand_questions, cowork_errand_answers, cowork_errand_pages,
    cowork_errand_events, cowork_page_bytes IN ACCESS EXCLUSIVE MODE;

ALTER TABLE cowork_errands DROP COLUMN start_over;
DROP TABLE cowork_errand_pages;
DELETE FROM cowork_errand_events WHERE let_page IS NOT NULL;
ALTER TABLE cowork_errand_events
    DROP COLUMN let_page,
    DROP COLUMN let_opens,
    DROP COLUMN let_readers;
-- Their bytes leave the count of each page with them.
DELETE FROM cowork_errand_answers;
DELETE FROM cowork_errand_questions;
DROP TABLE cowork_errand_answers;
DROP TABLE cowork_errand_questions;
