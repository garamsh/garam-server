-- Back to marks that nothing holds. The marks stay as they are.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER bot_seat_mail_mark_rises ON bot_seat_mail;
DROP TRIGGER cowork_blobs_mark_rises ON cowork_blobs;
DROP TRIGGER cowork_comments_mark_rises ON cowork_comments;
DROP TRIGGER cowork_nodes_mark_rises ON cowork_nodes;
DROP TRIGGER messages_mark_rises ON messages;
DROP TRIGGER registered_bot_mail_mark_rises ON registered_bot_mail;
DROP TRIGGER task_answers_mark_rises ON task_answers;
DROP TRIGGER task_comments_mark_rises ON task_comments;
DROP TRIGGER task_questions_mark_rises ON task_questions;
DROP TRIGGER tasks_mark_rises ON tasks;
DROP TRIGGER team_mail_mark_rises ON team_mail;
DROP FUNCTION words_mark_rises();
