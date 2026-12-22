DROP TRIGGER presence_participant_gone ON registered_bots;
DROP TRIGGER presence_participant_gone ON org_members;
DROP FUNCTION presence_participant_gone();

CREATE OR REPLACE FUNCTION presence_bot_taken_over()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE presence_states SET status = 'online', since = now(), page = NULL
    WHERE runner = 'bot/' || NEW.bot_grn AND status = 'working';
    RETURN NULL;
END
$$;
