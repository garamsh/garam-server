SET LOCAL lock_timeout = '5s';

-- The IDs of what was deleted are forgotten. A build without these
-- tables makes no task, and 000254 is taken back only while none is
-- kept.
DROP TRIGGER task_gone_refuse ON tasks;
DROP TRIGGER task_gone_keep ON tasks;
DROP TRIGGER task_gone_comment_refuse ON task_comments;
DROP TRIGGER task_gone_comment_keep ON task_comments;
DROP FUNCTION task_gone_refuse(), task_gone_keep(), task_gone_comment_refuse(), task_gone_comment_keep();
DROP TABLE task_gone_comments, task_gone;

ALTER TABLE task_answers DROP CONSTRAINT task_answers_org_grn_task_id_question_id_fkey;
ALTER TABLE task_answers DROP CONSTRAINT task_answers_pkey, ADD PRIMARY KEY (question_id);
ALTER TABLE task_questions DROP CONSTRAINT task_questions_pkey, ADD PRIMARY KEY (id), ADD UNIQUE (org_grn, task_id, id);
ALTER TABLE task_answers ADD CONSTRAINT task_answers_org_grn_task_id_question_id_fkey
    FOREIGN KEY (org_grn, task_id, question_id) REFERENCES task_questions (org_grn, task_id, id) ON DELETE CASCADE;
ALTER TABLE task_moves DROP CONSTRAINT task_moves_pkey, ADD PRIMARY KEY (id);
ALTER TABLE task_comments DROP CONSTRAINT task_comments_pkey, ADD PRIMARY KEY (id);
