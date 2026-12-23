SET LOCAL lock_timeout = '5s';

DROP TRIGGER cowork_errands_end_with_session ON sessions;
DROP TRIGGER cowork_errands_left_with_member ON org_members;
DROP TRIGGER cowork_errands_gone_with_page ON cowork_nodes;
DROP FUNCTION cowork_errands_owner_left();
DROP FUNCTION cowork_errands_page_gone();
DROP FUNCTION cowork_errands_of_session_end();

CREATE OR REPLACE FUNCTION cowork_errand_recorded() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO cowork_errand_events (org_grn, owner_grn, errand_id, node_id, bot_grn, state, why)
    VALUES (NEW.org_grn, NEW.owner_grn, NEW.id, NEW.node_id, NEW.bot_grn, NEW.state, NEW.over_why);
    RETURN NULL;
END
$$;

ALTER TABLE cowork_errand_events
    DROP COLUMN session_id,
    DROP COLUMN run;

-- A run at work loses its session and its key with the columns below,
-- so nobody could keep it or end it, and 000200 would refuse it again.
UPDATE cowork_errands SET state = 'stopped', since = now() WHERE state = 'working';

-- The reason of before that says most nearly what these did.
UPDATE cowork_errands SET over_why = 'released' WHERE over_why IN ('device_gone', 'unreadable');

DROP INDEX cowork_errands_live_session;
DROP INDEX cowork_errands_node;
ALTER TABLE cowork_errands
    DROP CONSTRAINT cowork_errands_run,
    DROP CONSTRAINT cowork_errands_over_why_check,
    ADD CONSTRAINT cowork_errands_over_why_check CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left')),
    DROP COLUMN left_at,
    DROP COLUMN gone_at,
    DROP COLUMN stopped_why,
    DROP COLUMN fresh,
    DROP COLUMN conversation,
    DROP COLUMN heard_at,
    DROP COLUMN run_key,
    DROP COLUMN session_id;
