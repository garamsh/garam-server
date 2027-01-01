-- The events Cowork tells the Inbox (garam ADR-0475 decision 12,
-- garam-server ADR-0467 decision 13).

-- name: AddEvents :execrows
-- Writes an event for each of whom, people and bots, never who did it.
-- Of an organization, one who is no member or bot of it is not told.
INSERT INTO cowork_events (org_grn, kind, reader_grn, link, locator)
SELECT NULLIF(@org_grn::text, ''), @kind::text, w.who, @link::text, @locator::text
FROM (SELECT DISTINCT who FROM unnest(@whom::text[]) AS t(who)) w
WHERE w.who <> @by_grn::text AND (
    grn_type(w.who) <> 'bot' AND EXISTS (SELECT 1 FROM users u WHERE u.grn = w.who)
        AND (@org_grn::text = '' OR EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = @org_grn::text AND m.user_grn = w.who))
    OR grn_type(w.who) = 'bot'
        AND (@org_grn::text = '' OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = w.who AND b.org_grn = @org_grn::text AND b.state = 'active')));

-- name: NotifyEvents :exec
SELECT pg_notify('garam_service_events', '');

-- name: DropLinkEvents :exec
-- What waits to be told of a link that is no longer.
DELETE FROM cowork_events WHERE link = @link::text AND taken_at IS NULL;

-- name: LockEventTaking :one
-- One taker at a time for Cowork, in any process, until its transaction
-- ends.
SELECT pg_try_advisory_xact_lock(hashtextextended('garam:service-events:cowork', 0));

-- name: AddGone :exec
-- Takes a place of a link back from whoever holds a row of it: the base
-- knows who does. `*` is every place.
INSERT INTO cowork_events (org_grn, kind, reader_grn, link, locator)
VALUES (NULLIF(@org_grn::text, ''), 'gone', '', @link::text, @locator::text);

-- name: NextEvent :one
-- The first event that may be taken now. One that waits to be tried
-- again holds back what follows it on its link, and one set aside what
-- follows it for the same reader. With no_asking those that the policy
-- service must be asked about are left.
SELECT e.number, coalesce(e.org_grn, '')::text AS org_grn, e.kind, e.reader_grn, e.link, e.locator, e.at
FROM cowork_events e
WHERE e.taken_at IS NULL AND e.set_aside_at IS NULL AND e.next_at <= now()
  AND NOT (@no_asking::boolean AND e.org_grn IS NOT NULL
           AND (e.kind = 'shared' OR e.kind = 'mentioned' AND e.locator = ''))
  AND NOT EXISTS (SELECT 1 FROM cowork_events b
                  WHERE b.link = e.link AND b.taken_at IS NULL AND b.number < e.number
                    -- Another reader's holds back unless it is set aside,
                    -- or waits behind one of its reader's that is.
                    AND (b.reader_grn = e.reader_grn OR b.set_aside_at IS NULL AND NOT EXISTS (
                        SELECT 1 FROM cowork_events a
                        WHERE a.link = b.link AND a.reader_grn = b.reader_grn AND a.taken_at IS NULL
                          AND a.set_aside_at IS NOT NULL AND a.number < b.number)))
ORDER BY e.number
LIMIT 1
FOR UPDATE OF e;

-- name: MarkEventTaken :exec
UPDATE cowork_events SET taken_at = now() WHERE number = @number;

-- name: FailEvent :exec
-- The wait doubles from 10 seconds to an hour, and the tenth failure
-- sets the event aside.
UPDATE cowork_events SET tries = tries + 1,
    next_at = now() + LEAST(interval '10 seconds' * power(2, tries), interval '1 hour'),
    set_aside_at = CASE WHEN tries + 1 >= @max_tries::integer THEN now() END
WHERE number = @number AND taken_at IS NULL;

-- name: DeferEvent :exec
-- As FailEvent waits, without counting towards setting it aside.
UPDATE cowork_events SET unanswered = unanswered + 1,
    next_at = now() + LEAST(interval '10 seconds' * power(2, LEAST(tries + unanswered, 9)), interval '1 hour')
WHERE number = @number AND taken_at IS NULL;

-- name: EventsWaiting :one
SELECT coalesce(extract(epoch FROM now() - min(at)), 0)::float8 AS oldest_seconds,
    count(*) FILTER (WHERE set_aside_at IS NOT NULL) AS set_aside
FROM cowork_events WHERE taken_at IS NULL;

-- name: SweepEvents :exec
DELETE FROM cowork_events WHERE taken_at < now() - interval '7 days';

-- name: CopyShareNames :many
SELECT recipient_grn FROM cowork_shares WHERE copy_id = @copy_id::uuid ORDER BY recipient_grn;

-- name: SaidComments :many
-- The comments of ids on a page of the organization, or on a copy where
-- none is named.
SELECT k.id, coalesce(k.node_id, k.copy_id)::uuid AS on_id, coalesce(c.owner_grn, '')::text AS copy_owner,
    k.author_grn, k.body, k.body_sealed, k.key_version, k.edited_at, k.deleted,
    coalesce(k.outside, true)::boolean AS outside
FROM cowork_comments k
LEFT JOIN cowork_nodes n ON n.id = k.node_id
LEFT JOIN cowork_copies c ON c.id = k.copy_id
WHERE k.id = ANY(@ids::uuid[])
    AND CASE WHEN @org_grn::text = '' THEN k.copy_id IS NOT NULL ELSE n.org_grn = @org_grn::text END;

-- name: SharedByOf :many
SELECT coalesce(node_id, copy_id)::uuid AS on_id, shared_by FROM cowork_shares
WHERE recipient_grn = @reader::text AND (node_id = ANY(@ids::uuid[]) OR copy_id = ANY(@ids::uuid[]))
ORDER BY shared_at;

-- name: DropEvents :exec
-- Every event, for a move of tasks that is taken back.
DELETE FROM cowork_events;

-- name: EraseEventsTo :exec
-- The events not yet swept that tell one who is erased.
DELETE FROM cowork_events WHERE reader_grn = ANY(@readers::text[]);

-- name: TakeBackCopiesOf :exec
-- The rows others hold of a person's own copies of pages, which go with
-- the account: the base takes them back by the link.
INSERT INTO cowork_events (kind, reader_grn, link, locator)
SELECT 'gone', '', 'grn:root/iam/document/' || c.id::text, '*' FROM cowork_copies c WHERE c.owner_grn = @owner_grn::text;
