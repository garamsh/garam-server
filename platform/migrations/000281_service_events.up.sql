-- The events a service tells the Inbox (garam ADR-0475 decision 12;
-- garam-server ADR-0467 decision 13, ADR-0495).
--
-- What this adds:
--   cowork_events: one event Cowork tells, until the base has taken it
--       into the Inbox and for 7 days after. It names who is told and
--       what it is about by a link, and holds no word.
--   notice_moving: whether the notices of no organization have moved to
--       the base. Until moved_at is set Cowork keeps them in
--       cowork_notices, and after that in cowork_events, never both. A
--       writer reads the row FOR SHARE in the transaction that keeps the
--       notice; the move locks it FOR UPDATE in the transaction that
--       copies the notices and sets moved_at. Its one row is made here,
--       so that there is a row to lock.
--   inbox_rows of the type event: of no task, and of no organization
--       where the event is of none.
--
-- What this does to stored rows: nothing. A server of the release before
-- writes the rows of tasks and of companies as it did.
-- A lock that is not had in 5 seconds is given up, so that nobody queues
-- behind the wait, and asked for again, 12 times in all. A run that ends
-- without it is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs IN SHARE ROW EXCLUSIVE MODE;
            LOCK TABLE inbox_rows IN ACCESS EXCLUSIVE MODE;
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

CREATE TABLE cowork_events (
    number       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- NULL for an event of no organization, which is of a person's copy
    -- of a page.
    org_grn      text REFERENCES orgs (grn) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('mentioned', 'replied', 'shared', 'gone')),
    -- Empty on a gone that takes a place back from whoever holds it.
    reader_grn   text NOT NULL CHECK (reader_grn <> '' OR kind = 'gone'),
    -- The link without its locator, and the locator, empty where none.
    link         text NOT NULL CHECK (link <> '' AND strpos(link, '#') = 0),
    locator      text NOT NULL DEFAULT '',
    at           timestamptz NOT NULL DEFAULT now(),
    tries        integer NOT NULL DEFAULT 0,
    next_at      timestamptz NOT NULL DEFAULT now(),
    -- How often the policy service did not answer about it, which is not
    -- counted towards setting it aside.
    unanswered   integer NOT NULL DEFAULT 0,
    taken_at     timestamptz,
    set_aside_at timestamptz
);
-- What waits, in the order it was written, and what holds back a link.
CREATE INDEX cowork_events_waiting ON cowork_events (number) WHERE taken_at IS NULL;
CREATE INDEX cowork_events_waiting_link ON cowork_events (link, number) WHERE taken_at IS NULL;
CREATE INDEX cowork_events_taken ON cowork_events (taken_at) WHERE taken_at IS NOT NULL;

CREATE TABLE notice_moving (
    one      boolean PRIMARY KEY DEFAULT true CHECK (one),
    moved_at timestamptz
);
INSERT INTO notice_moving (one) VALUES (true);

ALTER TABLE inbox_rows
    ALTER COLUMN org_grn DROP NOT NULL,
    ALTER COLUMN of_id DROP NOT NULL,
    -- The service that told the event and its number in it, which make one
    -- row though it is given twice, its kind, and the locator of what it
    -- is about.
    ADD COLUMN service text,
    ADD COLUMN event bigint,
    ADD COLUMN event_kind text CHECK (event_kind IN ('mentioned', 'replied', 'shared')),
    ADD COLUMN locator text,
    ADD COLUMN gone_at timestamptz,
    ADD CONSTRAINT inbox_rows_event UNIQUE (service, event),
    DROP CONSTRAINT inbox_rows_of_check,
    -- A notice of a connection is of the kind event too, so an event of a
    -- service is told by of_type.
    ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
         OR kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
         OR kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL
         OR kind = 'event' AND of_type = 'event' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event'));
CREATE INDEX inbox_rows_of_link ON inbox_rows (link, owner_grn) WHERE of_type = 'event';
CREATE INDEX inbox_rows_gone ON inbox_rows (gone_at) WHERE gone_at IS NOT NULL;
