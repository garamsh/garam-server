-- An automation that comes due is a turn of its maker's chat with the
-- bot (garam ADR-0481 decision 13).
--
-- What this adds:
--   bot_chat_turns.automation_id: of a turn of the kind automation, the
--       one it is of, which may be gone since.
--
-- What this does to stored rows: nothing, as no turn of the kind was
-- written before.
--
-- The table is locked first: a lock that is not had in 5 seconds is given
-- up, and asked for again, 12 times in all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE bot_chat_turns IN ACCESS EXCLUSIVE MODE;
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

ALTER TABLE bot_chat_turns ADD COLUMN automation_id uuid;
ALTER TABLE bot_chat_turns ADD CONSTRAINT bot_chat_turns_automation_check
    CHECK ((kind = 'automation') = (automation_id IS NOT NULL) AND (kind <> 'automation' OR message_id IS NOT NULL)) NOT VALID;
ALTER TABLE bot_chat_turns VALIDATE CONSTRAINT bot_chat_turns_automation_check;
CREATE INDEX bot_chat_turns_of_automation ON bot_chat_turns (automation_id)
    WHERE automation_id IS NOT NULL AND completed_at IS NULL;
