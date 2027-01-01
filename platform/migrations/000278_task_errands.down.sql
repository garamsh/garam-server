-- The foreign keys come back. A row they would refuse is of an errand
-- over a task, which goes with these tables, so it is deleted: nothing
-- goes on in a conversation whose errand is gone. A row under an ID
-- that is a page's too stays, and holds that page's next conversation
-- to more, never to less.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER cowork_errand_reads_parent ON cowork_errand_reads;
DROP TRIGGER cowork_errand_pages_parent ON cowork_errand_pages;
DROP TRIGGER cowork_errand_reads_go_with_page ON cowork_nodes;
DROP TRIGGER cowork_errand_reads_go_with_task ON tasks;
DROP TRIGGER cowork_errand_pages_go_with_question ON cowork_errand_questions;
DROP TRIGGER task_errands_end_with_task ON tasks;
DROP TRIGGER task_errands_end_with_session ON sessions;
DROP TRIGGER task_errands_end_with_switch ON personal_bots;
DROP TRIGGER task_errands_end_with_bot ON personal_bots;
DROP TRIGGER task_errands_end_with_suspension ON org_members;
DROP TRIGGER task_errands_end_with_member ON org_members;
DROP TRIGGER orgs_leave_no_task_errand ON orgs;

DELETE FROM cowork_errand_reads r WHERE NOT EXISTS (SELECT 1 FROM cowork_nodes n WHERE n.id = r.node_id);
DELETE FROM cowork_errand_pages p WHERE NOT EXISTS (SELECT 1 FROM cowork_errand_questions q WHERE q.id = p.question_id);

ALTER TABLE cowork_errand_reads ADD CONSTRAINT cowork_errand_reads_node_id_fkey
    FOREIGN KEY (node_id) REFERENCES cowork_nodes (id) ON DELETE CASCADE;
ALTER TABLE cowork_errand_pages ADD CONSTRAINT cowork_errand_pages_question_id_fkey
    FOREIGN KEY (question_id) REFERENCES cowork_errand_questions (id) ON DELETE CASCADE;

DROP TABLE task_errand_answers, task_errand_questions, task_errand_events, task_errands;
DROP INDEX tasks_id;
DROP FUNCTION cowork_errand_reads_of_page_gone, cowork_errand_reads_of_task_gone,
    cowork_errand_pages_of_question_gone, cowork_errand_reads_held, cowork_errand_pages_held,
    task_marked_by_errand, task_errand_recorded, task_errands_of_task_end, task_errands_of_session_end,
    task_errands_of_bot_end, task_errands_of_member_end, task_errands_of_deleted_org;
