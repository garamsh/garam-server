-- What bots are called with in Slack, and for how long it is kept (ADR-0478
-- decisions 8, 13 and 15).
--
-- What this adds:
--   slack_threads: a thread that a bot was called in, which bot was last,
--       and how many messages there no bot was given.
--   slack_calls: who called which bot where, and no word of it. It
--       outlives the channel and the connection.
--   slack_words: what linked members wrote in such threads, sealed under
--       the organization's space key, each with a time to go.
--   slack_words_given: which conversation of a bot was given which of them.
--       With the first that goes the conversation does, whatever deletes
--       it: its name is put among those the bot's process forgets, the run
--       in it is told to stop, and an ask of it ends.
--   slack_words_gone: the messages deleted or changed in Slack, by their
--       time alone, so that one Slack tells of again is not kept.
--
-- What this does to stored rows: nothing.
--
-- The tables its rows name are locked first. A lock that is not had in 5
-- seconds is given up, and asked for again, 12 times in all, as migration
-- 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs, users, cowork_space_keys, slack_channels IN SHARE ROW EXCLUSIVE MODE;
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

CREATE TABLE slack_threads (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    -- The time of the thread's first message.
    thread     text NOT NULL CHECK (char_length(thread) BETWEEN 1 AND 32),
    bot_grn    text NOT NULL,
    called_at  timestamptz NOT NULL,
    not_given  bigint NOT NULL DEFAULT 0,
    UNIQUE (channel_id, thread)
);
CREATE INDEX slack_threads_called ON slack_threads (called_at);

CREATE TABLE slack_calls (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn   text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    user_grn  text NOT NULL,
    bot_grn   text NOT NULL,
    team_id   text NOT NULL,
    -- Slack's ID of the channel, and the time of the message in it.
    channel   text NOT NULL,
    ts        text NOT NULL,
    called_at timestamptz NOT NULL,
    UNIQUE (org_grn, channel, ts)
);
CREATE INDEX slack_calls_called ON slack_calls (called_at);

CREATE TABLE slack_words (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    channel_id  uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    thread_id   uuid NOT NULL REFERENCES slack_threads (id) ON DELETE CASCADE,
    ts          text NOT NULL CHECK (char_length(ts) BETWEEN 1 AND 32),
    user_grn    text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    -- NULL for what only stands beside a call.
    call_id     uuid UNIQUE REFERENCES slack_calls (id) ON DELETE SET NULL,
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    -- Whether Slack sent more with it than what was typed.
    left_out    boolean NOT NULL,
    written_at  timestamptz NOT NULL,
    goes_at     timestamptz NOT NULL,
    UNIQUE (channel_id, ts),
    FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CHECK (goes_at <= written_at + interval '3 days'),
    CHECK (octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX slack_words_go ON slack_words (goes_at);
CREATE INDEX slack_words_of_thread ON slack_words (thread_id, written_at);
CREATE INDEX slack_words_of_key ON slack_words (org_grn, key_version);
CREATE INDEX slack_words_who ON slack_words (user_grn);

CREATE TABLE slack_words_given (
    word_id      uuid NOT NULL REFERENCES slack_words (id) ON DELETE CASCADE,
    conversation uuid NOT NULL,
    org_grn      text NOT NULL,
    bot_grn      text NOT NULL,
    -- The last run in the conversation.
    run_id       uuid NOT NULL,
    PRIMARY KEY (word_id, conversation)
);
CREATE INDEX slack_words_given_in ON slack_words_given (conversation);
CREATE INDEX slack_words_given_to ON slack_words_given (run_id);

CREATE TABLE slack_words_gone (
    channel_id uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    ts         text NOT NULL CHECK (char_length(ts) BETWEEN 1 AND 32),
    gone_at    timestamptz NOT NULL,
    PRIMARY KEY (channel_id, ts)
);
CREATE INDEX slack_words_gone_at ON slack_words_gone (gone_at);

-- The organization is asked for, since its own deletion comes here too.
CREATE FUNCTION slack_conversation_goes() RETURNS trigger LANGUAGE plpgsql AS $$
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

CREATE TRIGGER slack_conversation_goes AFTER DELETE ON slack_words_given
    FOR EACH ROW EXECUTE FUNCTION slack_conversation_goes();
