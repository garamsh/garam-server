SET LOCAL lock_timeout = '5s';

DROP TRIGGER tasks_conversations_forgotten ON tasks;
DROP FUNCTION tasks_forget_conversations();
DROP TRIGGER bot_runs_conversation_kept ON bot_runs;
DROP FUNCTION bot_runs_keep_conversation();
DROP TABLE bot_task_conversations;
