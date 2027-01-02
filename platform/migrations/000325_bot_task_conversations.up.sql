-- The names of the conversations a cluster's bot has had over a task, so
-- that deleting the task has them forgotten (garam ADR-0526 decision 10).
-- A run is removed 90 days after it ends and took the name with it; the
-- row here stays as long as the task does. It holds no word.
--
-- What this does to stored rows: the names of the runs still kept are
-- filled in. A name whose run was removed before this is not known.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_task_conversations (
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id      uuid NOT NULL,
    bot_grn      text NOT NULL,
    conversation uuid NOT NULL,
    PRIMARY KEY (task_id, bot_grn, conversation)
);
CREATE INDEX bot_task_conversations_bot ON bot_task_conversations (bot_grn);

-- A name is kept in the transaction that gives it to a run. A run at a
-- person's desktop has none to keep: a desktop is told to forget nothing.
CREATE FUNCTION bot_runs_keep_conversation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO bot_task_conversations (org_grn, task_id, bot_grn, conversation)
    SELECT t.org_grn, t.id, NEW.bot_grn, NEW.conversation::uuid
    FROM tasks t WHERE t.org_grn = NEW.org_grn AND t.id = NEW.task_id
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_runs_conversation_kept AFTER INSERT OR UPDATE OF task_id, conversation ON bot_runs
    FOR EACH ROW WHEN (NEW.task_id IS NOT NULL AND NEW.conversation IS NOT NULL AND NEW.session_id IS NULL)
    EXECUTE FUNCTION bot_runs_keep_conversation();

-- A task's names go to those its bots are to forget in the transaction
-- that deletes it. A task that goes with its organization has nobody
-- left to tell.
CREATE FUNCTION tasks_forget_conversations() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    WITH gone AS (
        DELETE FROM bot_task_conversations WHERE task_id = OLD.id AND org_grn = OLD.org_grn
        RETURNING org_grn, bot_grn, conversation
    )
    INSERT INTO bot_chat_forgets (context_id, org_grn, bot_grn)
    SELECT g.conversation, g.org_grn, g.bot_grn FROM gone g
    WHERE EXISTS (SELECT 1 FROM orgs o WHERE o.grn = g.org_grn)
    ON CONFLICT (context_id) DO NOTHING;
    RETURN NULL;
END
$$;
CREATE TRIGGER tasks_conversations_forgotten AFTER DELETE ON tasks
    FOR EACH ROW EXECUTE FUNCTION tasks_forget_conversations();

INSERT INTO bot_task_conversations (org_grn, task_id, bot_grn, conversation)
SELECT DISTINCT t.org_grn, t.id, r.bot_grn, r.conversation::uuid
FROM bot_runs r JOIN tasks t ON t.org_grn = r.org_grn AND t.id = r.task_id
WHERE r.conversation IS NOT NULL AND r.session_id IS NULL;
