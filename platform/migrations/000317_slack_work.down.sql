-- What waits of the calls from Slack ends: the release before this one
-- starts no bot for one and posts no answer.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION slack_conversation_goes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO bot_chat_forgets (context_id, org_grn, bot_grn)
    SELECT OLD.conversation, grn, OLD.bot_grn FROM orgs WHERE grn = OLD.org_grn
    ON CONFLICT DO NOTHING;
    DELETE FROM slack_words_given WHERE conversation = OLD.conversation;
    UPDATE bot_runs SET stop_at = now() WHERE id = OLD.run_id AND ended_at IS NULL AND stop_at IS NULL;
    UPDATE connection_calls SET state = 'lapsed', revision = revision + 1, ended_at = now()
    WHERE run_id = OLD.run_id AND state = 'waiting';
    RETURN NULL;
END $$;
DROP TABLE slack_notices;
DROP TABLE slack_answers;
DROP TABLE slack_lines;
DROP TRIGGER slack_call_leaves_the_inbox ON slack_calls;
DROP FUNCTION slack_call_leaves_the_inbox();

DELETE FROM inbox_rows WHERE of_type = 'slack_call';
DROP INDEX inbox_rows_of_slack_call;
DO $$
DECLARE
    v_was text := (SELECT pg_get_constraintdef(oid) FROM pg_constraint
        WHERE conrelid = 'inbox_rows'::regclass AND conname = 'inbox_rows_of_check');
BEGIN
    v_was := substring(v_was FROM 'ELSE (.*)\s+END');
    ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
    EXECUTE 'ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (' || v_was || ')';
END
$$;

-- A run is kept for who asked in it. Of one from Slack the release before
-- this one can show nothing.
DELETE FROM bot_chat_turns WHERE kind = 'slack';
DELETE FROM bot_runs WHERE kind = 'slack';
ALTER TABLE bot_chat_turns DROP CONSTRAINT bot_chat_turns_kind_check;
ALTER TABLE bot_chat_turns ADD CONSTRAINT bot_chat_turns_kind_check CHECK (kind IN ('chat', 'given', 'automation', 'wait'));
DROP INDEX bot_runs_starts_of_org;
CREATE INDEX bot_runs_starts_of_org ON bot_runs (org_grn, begun_at) WHERE kind IN ('given', 'automation', 'wait');
ALTER TABLE bot_runs DROP CONSTRAINT bot_runs_kind_check;
ALTER TABLE bot_runs ADD CONSTRAINT bot_runs_kind_check CHECK (kind IN ('chat', 'given', 'automation', 'wait', 'owner'));
