-- The calls a bot makes of its connections (ADR-0477 decisions 6 to 13).
--
-- What this adds:
--   connection_calls: one row for each call that is no read, made before
--       anything is handed to the service. It outlives the connection.
--   audit_connection_calls: one row for each call, a read among them,
--       with no argument and no word of the service. A trigger keeps the
--       row of each row of connection_calls.
--   inbox_rows: a `request`, which is of a call and of no task.
--
-- What the arguments, the line of why and the answer say is sealed under
-- the organization's space key in asked and answered.
--
-- What this does to stored rows: nothing; no row of inbox_rows changes.
SET LOCAL lock_timeout = '5s';

CREATE TABLE connection_calls (
    id                uuid PRIMARY KEY,
    org_grn           text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn           text NOT NULL,
    connection        text NOT NULL,
    provider          text NOT NULL,
    connection_number bigint NOT NULL,
    tool              text NOT NULL,
    run_id            uuid NOT NULL,
    -- The chat turn of the run, NULL for work of no chat. It is no
    -- foreign key: a turn goes with its chat, and the row is kept.
    turn_id           uuid,
    -- The bot's own key of the request.
    request_id        uuid NOT NULL,
    -- Who asked for the run.
    askers            text[] NOT NULL,
    -- Whether a person was asked, and who answers for the bot then.
    was_asked         boolean NOT NULL,
    state             text NOT NULL CHECK (state IN
        ('waiting', 'handing', 'done', 'failed', 'unclear', 'denied', 'canceled', 'lapsed', 'ended')),
    reason            text CHECK (reason IN ('stopped', 'chat_deleted', 'task_over', 'bot_gone',
        'asker_gone', 'connection_gone', 'blocked', 'not_handed', 'refused', 'reconnect_needed',
        'no_answer', 'service_failed')),
    -- Goes up with each change of the state, and names what was shown.
    revision          bigint NOT NULL DEFAULT 1,
    -- How often the row was handed to the service, by which an answer
    -- that comes late is told from one a press has overtaken.
    handovers         integer NOT NULL DEFAULT 0,
    digest            text NOT NULL,
    -- Who pressed last, and who pressed allow or send again last; NULL
    -- where nobody did.
    answered_by       text,
    allowed_by        text,
    asked             bytea,
    answered          bytea,
    key_version       integer CHECK (key_version >= 1),
    asked_at          timestamptz NOT NULL DEFAULT now(),
    handed_at         timestamptz,
    ended_at          timestamptz,
    UNIQUE (org_grn, bot_grn, connection, request_id),
    FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CHECK (grn_org(bot_grn) = grn_id(org_grn)),
    CHECK (asked IS NULL OR (key_version IS NOT NULL AND octet_length(asked) >= 33
        AND substring(asked FOR 5) = '\x01'::bytea || int4send(key_version))),
    CHECK (answered IS NULL OR (key_version IS NOT NULL AND octet_length(answered) >= 33
        AND substring(answered FOR 5) = '\x01'::bytea || int4send(key_version)))
);
CREATE INDEX connection_calls_of_key ON connection_calls (org_grn, key_version);
CREATE INDEX connection_calls_open ON connection_calls (org_grn, bot_grn) WHERE state = 'waiting';
CREATE INDEX connection_calls_unsettled ON connection_calls (state, asked_at) WHERE ended_at IS NULL;
CREATE INDEX connection_calls_kept ON connection_calls (ended_at) WHERE asked IS NOT NULL;
CREATE INDEX connection_calls_of_run ON connection_calls (run_id);
CREATE INDEX connection_calls_of_turn ON connection_calls (turn_id) WHERE turn_id IS NOT NULL;

CREATE TABLE audit_connection_calls (
    call_id    uuid PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    run_id     uuid NOT NULL,
    askers     text[] NOT NULL,
    connection text NOT NULL,
    tool       text NOT NULL,
    reads      boolean NOT NULL,
    allowed_by text,
    outcome    text NOT NULL,
    reason     text,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_connection_calls_of_org ON audit_connection_calls (org_grn, at DESC, call_id DESC);

CREATE FUNCTION connection_call_recorded() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO audit_connection_calls
        (call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, allowed_by, outcome, reason)
    VALUES (NEW.id, NEW.org_grn, NEW.bot_grn, NEW.run_id, NEW.askers, NEW.connection, NEW.tool,
        false, NEW.allowed_by, NEW.state, NEW.reason)
    ON CONFLICT (call_id) DO UPDATE SET askers = EXCLUDED.askers, allowed_by = EXCLUDED.allowed_by,
        outcome = EXCLUDED.outcome, reason = EXCLUDED.reason, at = now();
    RETURN NULL;
END
$$;
CREATE TRIGGER connection_call_recorded AFTER INSERT OR UPDATE OF state ON connection_calls
    FOR EACH ROW EXECUTE FUNCTION connection_call_recorded();

-- A waiting call is canceled in the transaction that ends its work
-- (decision 11).

-- The bot no longer has the connection: taken from it, disconnected, or
-- the bot itself is gone. It is read at the commit, so that the two are
-- told apart and a row given again in the same transaction cancels
-- nothing.
CREATE FUNCTION connection_calls_of_gift_canceled() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE connection_calls c SET state = 'canceled', revision = c.revision + 1, ended_at = now(),
        reason = CASE WHEN EXISTS (
            SELECT 1 FROM bots b WHERE b.org_grn = c.org_grn AND b.grn = c.bot_grn
            UNION ALL SELECT 1 FROM placed_bots b WHERE b.org_grn = c.org_grn AND b.grn = c.bot_grn
            UNION ALL SELECT 1 FROM registered_bots b
                WHERE b.org_grn = c.org_grn AND b.grn = c.bot_grn AND b.state = 'active'
        ) THEN 'connection_gone' ELSE 'bot_gone' END
    WHERE c.org_grn = OLD.org_grn AND c.bot_grn = OLD.bot_grn AND c.connection = OLD.name
      AND c.state = 'waiting'
      AND NOT EXISTS (SELECT 1 FROM connection_bots g
          WHERE g.org_grn = OLD.org_grn AND g.name = OLD.name AND g.bot_grn = OLD.bot_grn);
    RETURN NULL;
END
$$;
CREATE CONSTRAINT TRIGGER connection_calls_of_gift_canceled AFTER DELETE ON connection_bots
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION connection_calls_of_gift_canceled();

-- A person told the run to stop.
CREATE FUNCTION connection_calls_of_run_canceled() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE connection_calls SET state = 'canceled', reason = 'stopped', revision = revision + 1, ended_at = now()
    WHERE run_id = NEW.id AND state = 'waiting';
    RETURN NULL;
END
$$;
CREATE TRIGGER connection_calls_of_run_canceled AFTER UPDATE OF stop_at ON bot_runs
    FOR EACH ROW WHEN (OLD.stop_at IS NULL AND NEW.stop_at IS NOT NULL)
    EXECUTE FUNCTION connection_calls_of_run_canceled();

-- The chat was deleted, and its turns with it.
CREATE FUNCTION connection_calls_of_turn_canceled() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE connection_calls SET state = 'canceled', reason = 'chat_deleted', revision = revision + 1, ended_at = now()
    WHERE turn_id = OLD.id AND state = 'waiting';
    RETURN NULL;
END
$$;
CREATE TRIGGER connection_calls_of_turn_canceled AFTER DELETE ON bot_chat_turns
    FOR EACH ROW EXECUTE FUNCTION connection_calls_of_turn_canceled();

-- A row of the Inbox is of a task, or of a call that asks.
ALTER TABLE inbox_rows ALTER COLUMN task_id DROP NOT NULL;
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_kind_check;
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_type_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
    (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL)
    OR (kind = 'request' AND of_type = 'call' AND task_id IS NULL)) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
CREATE UNIQUE INDEX inbox_rows_of_call ON inbox_rows (owner_grn, of_id) WHERE of_type = 'call';
