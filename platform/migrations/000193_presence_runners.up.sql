-- What runs a participant, and what it last said of them (ADR-0395
-- decision 1). A status counts while its runner was heard within 90
-- seconds, read against the clock, so it ends with no write.
-- org_presence is written no longer and goes in a later release, since
-- the process of before still writes it while this one starts.
--
-- A bot whose work is taken over, by a new epoch of its assignment or a
-- new lineage of its execution, is at work no longer: a trigger makes
-- its runner's 'working' 'online' in the transaction that takes it over.
--
-- orgs, bot_executions and bot_assignments take no write until this
-- commits. A lock that is not had in 5 seconds is given up, so that
-- nobody queues behind the wait, and asked for again, 12 times in all.
-- A run that ends without it is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs, bot_executions, bot_assignments IN SHARE ROW EXCLUSIVE MODE;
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

CREATE TABLE presence_runners (
    -- Names what runs them: a PC's session, a session in one
    -- organization, or one bot's process (platform/internal/presence).
    runner    text PRIMARY KEY,
    -- The person or the bot it is of, by which one not heard for a
    -- month is deleted.
    owner_grn text NOT NULL,
    -- How many changes a PC told; 0 for a runner that counts none.
    revision  bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    heard_at  timestamptz NOT NULL
);

CREATE INDEX presence_runners_owner_idx ON presence_runners (owner_grn, heard_at);

CREATE TABLE presence_states (
    runner          text NOT NULL REFERENCES presence_runners (runner) ON DELETE CASCADE,
    participant_grn text NOT NULL,
    -- Null for a person's own bot, which is in no organization's list.
    org_grn         text REFERENCES orgs (grn) ON DELETE CASCADE,
    status          text NOT NULL CHECK (status IN ('online', 'away', 'working', 'offline')),
    since           timestamptz NOT NULL,
    -- The page in hand, of the same organization. A page deleted since
    -- has no title to tell, so no foreign key holds it.
    page            uuid,
    PRIMARY KEY (runner, participant_grn),
    CHECK (page IS NULL OR (status = 'working' AND org_grn IS NOT NULL))
);

CREATE INDEX presence_states_org_idx ON presence_states (org_grn, participant_grn);
CREATE INDEX presence_states_participant_idx ON presence_states (participant_grn);

CREATE FUNCTION presence_bot_taken_over()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE presence_states SET status = 'online', since = now(), page = NULL
    WHERE runner = 'bot/' || NEW.bot_grn AND status = 'working';
    RETURN NULL;
END
$$;

CREATE TRIGGER presence_bot_taken_over
    AFTER UPDATE OF epoch ON bot_assignments
    FOR EACH ROW WHEN (OLD.epoch IS DISTINCT FROM NEW.epoch)
    EXECUTE FUNCTION presence_bot_taken_over();

CREATE TRIGGER presence_bot_taken_over
    AFTER UPDATE OF lineage ON bot_executions
    FOR EACH ROW WHEN (OLD.lineage IS DISTINCT FROM NEW.lineage)
    EXECUTE FUNCTION presence_bot_taken_over();
