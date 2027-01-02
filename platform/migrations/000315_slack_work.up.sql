-- A call from Slack starts the bot it calls (ADR-0478 decisions 8 to 10).
--
-- What this adds:
--   bot_runs and bot_chat_turns take the kind slack, and the hourly limit
--       of an organization counts it.
--   inbox_rows takes a row of a call, which goes with the call.
--   slack_lines: what garam's own line in the thread of a call says, until
--       there is nothing more to say of that call.
--   slack_answers: what a bot said last in the run of a call, sealed, from
--       the end of the run until it is made a call of the connection.
--   slack_notices: what somebody in a channel is told alone, once in ten
--       minutes, and that it was told.
--   The conversation that goes with its words stops the turn that is at
--       work in it, which is where the bot's process hears of it.
--
-- What this does to stored rows: nothing. The checks are widened, and
-- migration 000316 reads the rows there are for them, so that no table is
-- held for it here.
--
-- The tables it changes are locked first, in the order their writers take
-- them. A lock that is not had in 5 seconds is given up, and asked for
-- again, 12 times in all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE bot_chat_turns, bot_runs, inbox_rows IN ACCESS EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

ALTER TABLE bot_runs DROP CONSTRAINT bot_runs_kind_check;
ALTER TABLE bot_runs ADD CONSTRAINT bot_runs_kind_check
    CHECK (kind IN ('chat', 'given', 'automation', 'wait', 'owner', 'slack')) NOT VALID;
DROP INDEX bot_runs_starts_of_org;
CREATE INDEX bot_runs_starts_of_org ON bot_runs (org_grn, begun_at) WHERE kind IN ('given', 'automation', 'wait', 'slack');

ALTER TABLE bot_chat_turns DROP CONSTRAINT bot_chat_turns_kind_check;
ALTER TABLE bot_chat_turns ADD CONSTRAINT bot_chat_turns_kind_check
    CHECK (kind IN ('chat', 'given', 'automation', 'wait', 'slack')) NOT VALID;

-- The check of before is kept as it stands, and a row of a call is the one
-- it is not asked of.
DO $$
DECLARE
    v_was text := (SELECT pg_get_constraintdef(oid) FROM pg_constraint
        WHERE conrelid = 'inbox_rows'::regclass AND conname = 'inbox_rows_of_check');
BEGIN
    v_was := regexp_replace(regexp_replace(v_was, '^CHECK ', ''), ' NOT VALID$', '');
    ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
    EXECUTE 'ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (CASE WHEN kind = ''slack'' OR of_type = ''slack_call''
        THEN kind = ''slack'' AND of_type = ''slack_call'' AND of_id IS NOT NULL AND org_grn IS NOT NULL
            AND num_nonnulls(task_id, company, notice, subject, service, event, event_kind, locator, thread_id, gone_at) = 0
        ELSE ' || v_was || ' END) NOT VALID';
END
$$;
CREATE UNIQUE INDEX inbox_rows_of_slack_call ON inbox_rows (of_id) WHERE of_type = 'slack_call';

CREATE FUNCTION slack_call_leaves_the_inbox() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM inbox_rows WHERE of_type = 'slack_call' AND of_id = OLD.id;
    RETURN NULL;
END $$;
CREATE TRIGGER slack_call_leaves_the_inbox AFTER DELETE ON slack_calls
    FOR EACH ROW EXECUTE FUNCTION slack_call_leaves_the_inbox();

CREATE TABLE slack_lines (
    call_id    uuid PRIMARY KEY REFERENCES slack_calls (id) ON DELETE CASCADE,
    channel_id uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    thread     text NOT NULL,
    -- Why the call starts nothing any more: its caller may give the bot no
    -- work, the bot has the channel no more, or its row was put aside. NULL
    -- while it may.
    closed     text CHECK (closed IN ('caller', 'channel', 'aside')),
    -- What came of the bot's last words where they were not made a call of
    -- the connection.
    answer     text CHECK (answer IN ('none', 'refused')),
    -- What the line says, and Slack's time of it, which names it there.
    says       text NOT NULL DEFAULT '',
    ts         text,
    -- How often the call was started. One that is started again while its
    -- line is ended keeps the line.
    starts     integer NOT NULL DEFAULT 1,
    -- When it is looked at next.
    next_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX slack_lines_next ON slack_lines (next_at);
CREATE INDEX slack_lines_of_channel ON slack_lines (channel_id);

CREATE TABLE slack_answers (
    call_id     uuid PRIMARY KEY REFERENCES slack_calls (id) ON DELETE CASCADE,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn     text NOT NULL,
    run_id      uuid NOT NULL,
    channel_id  uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    thread      text NOT NULL,
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    said_at     timestamptz NOT NULL DEFAULT now(),
    next_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CHECK (octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX slack_answers_said ON slack_answers (said_at);
CREATE INDEX slack_answers_next ON slack_answers (next_at);
CREATE INDEX slack_answers_of_key ON slack_answers (org_grn, key_version);
CREATE INDEX slack_answers_of_channel ON slack_answers (channel_id);

CREATE TABLE slack_notices (
    team_id    text NOT NULL REFERENCES slack_workspaces (team_id) ON DELETE CASCADE,
    -- Slack's IDs of the channel and of who is told.
    channel    text NOT NULL,
    slack_user text NOT NULL,
    -- The thread they wrote in, NULL where they wrote in none.
    thread     text,
    says       text NOT NULL CHECK (says IN ('link', 'name', 'two', 'none')),
    at         timestamptz NOT NULL DEFAULT now(),
    sent       boolean NOT NULL DEFAULT false,
    PRIMARY KEY (team_id, channel, slack_user)
);
CREATE INDEX slack_notices_at ON slack_notices (at);

-- Every run of the conversation stops, a turn before its run as every other
-- stop locks them. One that no process began is taken back as it is handed
-- out, so its turn is left.
CREATE OR REPLACE FUNCTION slack_conversation_goes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO bot_chat_forgets (context_id, org_grn, bot_grn)
    SELECT OLD.conversation, grn, OLD.bot_grn FROM orgs WHERE grn = OLD.org_grn
    ON CONFLICT DO NOTHING;
    DELETE FROM slack_words_given WHERE conversation = OLD.conversation;
    UPDATE bot_chat_turns t SET stopped_at = now()
    WHERE t.id IN (SELECT r.turn_id FROM bot_runs r
            WHERE r.bot_grn = OLD.bot_grn AND r.conversation = OLD.conversation::text AND r.ended_at IS NULL)
        AND t.begun_at IS NOT NULL AND t.stopped_at IS NULL AND t.completed_at IS NULL;
    UPDATE bot_runs SET stop_at = now()
    WHERE bot_grn = OLD.bot_grn AND conversation = OLD.conversation::text AND ended_at IS NULL AND stop_at IS NULL;
    UPDATE connection_calls SET state = 'lapsed', revision = revision + 1, ended_at = now()
    WHERE run_id = OLD.run_id AND state = 'waiting';
    RETURN NULL;
END $$;
