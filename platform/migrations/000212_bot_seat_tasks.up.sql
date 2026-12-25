-- The open tasks of a seat, given to its next bot or back to who gave
-- them (ADR-0393 decisions 8 and 9), and the name a seat goes by where a
-- task names it.
--
-- What this does to stored rows: nothing. A seat filled before keeps the
-- tasks it has until it is filled again or deleted.
SET LOCAL lock_timeout = '5s';

-- One row for each seat whose tasks are still to be moved, by `by_grn`
-- alone: to the bot that came, or, where `to_bot` is null, back, the
-- seat being gone. A page is done with once `after_page` has passed it,
-- and another process may go on from there at `due_at`. Once `walked`,
-- what is left are the pages of `bot_seat_task_left` to look at again.
CREATE TABLE bot_seat_task_moves (
    seat_grn   text PRIMARY KEY,
    -- Another one each time a process takes them, so that one that was
    -- too slow records nothing more.
    id         uuid NOT NULL DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    to_bot     text,
    by_grn     text,
    after_page uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    due_at     timestamptz NOT NULL DEFAULT now(),
    walked     boolean NOT NULL DEFAULT false,
    tries      integer NOT NULL DEFAULT 0,
    -- When a page was last passed, or all of them once more.
    passed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bot_seat_task_moves_due_idx ON bot_seat_task_moves (due_at);
CREATE INDEX bot_seat_task_moves_org_idx ON bot_seat_task_moves (org_grn);

-- A page whose task did not go where it was to. It is looked at `again`
-- where something failed, and where its task is about to be taken from a
-- deleted seat, with who gave it, so that a stop before the page is
-- passed keeps nobody from being told. The others are here until who gave
-- them is told, in one message for all of theirs.
CREATE TABLE bot_seat_task_left (
    seat_grn  text NOT NULL REFERENCES bot_seat_task_moves (seat_grn) ON DELETE CASCADE,
    page      uuid NOT NULL,
    giver_grn text,
    again     boolean NOT NULL,
    PRIMARY KEY (seat_grn, page),
    CONSTRAINT bot_seat_task_left_giver CHECK (again OR giver_grn IS NOT NULL)
);

-- A bot that comes has the seat's open tasks, whichever operation puts it
-- there, and one that leaves is given no more of them. Whoever confirmed
-- the request moves them, and the keeper where an operation of before
-- names nobody.
CREATE FUNCTION bot_seat_tasks_due() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM bot_seat_task_moves WHERE seat_grn = NEW.grn;
    IF NEW.bot_grn IS NOT NULL THEN
        INSERT INTO bot_seat_task_moves (seat_grn, org_grn, to_bot, by_grn)
        VALUES (NEW.grn, NEW.org_grn, NEW.bot_grn, coalesce(
            (SELECT q.by_grn FROM bot_seat_requests q
             WHERE q.seat_grn = NEW.grn AND q.bot_grn = NEW.bot_grn
             ORDER BY q.made_at DESC LIMIT 1),
            NEW.keeper_grn));
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_seat_tasks_due AFTER UPDATE OF bot_grn ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS DISTINCT FROM NEW.bot_grn) EXECUTE FUNCTION bot_seat_tasks_due();

-- A task names a seat by the name in its last terms.
CREATE OR REPLACE FUNCTION cowork_name(p_grn text)
 RETURNS text
 LANGUAGE sql
 STABLE
AS $function$
    SELECT coalesce(
        (SELECT u.nickname FROM users u WHERE u.grn = p_grn),
        (SELECT b.name FROM registered_bots b WHERE b.grn = p_grn),
        (SELECT b.name FROM bots b WHERE b.grn = p_grn),
        (SELECT d.name FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
         WHERE grn_type(p_grn) = 'bot' AND d.id = grn_id(p_grn) AND d.kind = 'Bot'
           AND grn_id(i.org_grn) = grn_org(p_grn)
           AND bot_is(p_grn, 'declared')
         LIMIT 1),
        (SELECT t.name FROM bot_seats s JOIN bot_seat_terms t ON t.seat_grn = s.grn AND t.version = s.version
         WHERE s.grn = p_grn), '')
$function$;
