-- name: ListChanges :many
-- The changes of an organization under the log's conditions, before a
-- position, newest first (ADR-0473 decision 15).
SELECT id, at, actor_kind, actor_grn, owner_grn, asked_by, session_id, operation, event, kind,
       item, item_name, member_grn, changed, before, after, turn_start, turn_outside,
       coalesce(undone_by, 0)::bigint AS undone_by, org_change_changed_by(id, NULL)::bigint AS changed_by
FROM org_changes
WHERE org_grn = @org_grn
  AND kind = ANY(@kinds::text[])
  AND (sqlc.narg('from_at')::timestamptz IS NULL OR at >= sqlc.narg('from_at'))
  AND at < @to_at
  AND (cardinality(@who::text[]) = 0 OR actor_grn = ANY(@who) OR owner_grn = ANY(@who) OR asked_by && @who)
  AND (@who_kind::text <> 'person'
       OR actor_kind = 'person' AND (cardinality(@who) = 0 OR actor_grn = ANY(@who)))
  AND (@who_kind <> 'bot' OR actor_kind = 'bot')
  AND (NOT @searched::boolean
       OR actor_grn = ANY(@found::text[]) OR owner_grn = ANY(@found) OR item = ANY(@found) OR member_grn = ANY(@found) OR asked_by && @found
       OR item = ANY(@held::text[])
          AND (strpos(lower(coalesce(item_name, '')), lower(@needle::text)) > 0
               OR strpos(lower(coalesce(before ->> 'name', '')), lower(@needle)) > 0
               OR strpos(lower(coalesce(after ->> 'name', '')), lower(@needle)) > 0))
  AND (@automatic::boolean OR actor_kind NOT IN ('garam', 'machine'))
  AND (at < @before_at OR at = @before_at AND (@before_all::boolean OR id < @before_id::bigint))
ORDER BY at DESC, id DESC
LIMIT @max_rows;

-- name: PendingInvitations :many
SELECT id::text FROM invitations
WHERE org_grn = @org_grn AND accepted_at IS NULL AND id::text = ANY(@ids::text[]);

-- name: GetChanges :many
-- The rows of an organization with the identifiers.
SELECT id, at, actor_kind, actor_grn, owner_grn, asked_by, session_id, operation, event, kind,
       item, item_name, member_grn, changed, before, after, turn_start, turn_outside,
       coalesce(undone_by, 0)::bigint AS undone_by, org_change_changed_by(id, NULL)::bigint AS changed_by
FROM org_changes
WHERE org_grn = @org_grn AND id = ANY(@ids::bigint[]);

-- name: TiedChanges :many
-- The rows on the other side of an undoing of those named: what undid
-- one, and what one undid.
SELECT id, at, actor_kind, actor_grn, owner_grn, asked_by, session_id, operation, event, kind,
       item, item_name, member_grn, changed, before, after, turn_start, turn_outside,
       coalesce(undone_by, 0)::bigint AS undone_by, org_change_changed_by(id, NULL)::bigint AS changed_by
FROM org_changes
WHERE org_grn = @org_grn
  AND (id = ANY(@undone_by::bigint[]) OR undone_by = ANY(@ids::bigint[]));

-- name: UndoneBy :one
-- The request that undid a row, empty where none did.
SELECT coalesce(u.request_id, '')::text AS request
FROM org_changes c JOIN org_changes u ON u.id = c.undone_by
WHERE c.org_grn = @org_grn AND c.id = @id;

-- name: CountAutomaticChanges :one
SELECT count(*) FROM (
    SELECT 1 FROM org_changes
    WHERE org_grn = @org_grn
      AND kind = ANY(@kinds::text[])
      AND (sqlc.narg('from_at')::timestamptz IS NULL OR at >= sqlc.narg('from_at'))
      AND at < @to_at
      AND (cardinality(@who::text[]) = 0 OR actor_grn = ANY(@who) OR owner_grn = ANY(@who) OR asked_by && @who)
      AND (@who_kind::text <> 'person'
           OR actor_kind = 'person' AND (cardinality(@who) = 0 OR actor_grn = ANY(@who)))
      AND (@who_kind <> 'bot' OR actor_kind = 'bot')
      AND (NOT @searched::boolean
           OR actor_grn = ANY(@found::text[]) OR owner_grn = ANY(@found) OR item = ANY(@found) OR member_grn = ANY(@found) OR asked_by && @found
           OR item = ANY(@held::text[])
              AND (strpos(lower(coalesce(item_name, '')), lower(@needle::text)) > 0
                   OR strpos(lower(coalesce(before ->> 'name', '')), lower(@needle)) > 0
                   OR strpos(lower(coalesce(after ->> 'name', '')), lower(@needle)) > 0))
      AND actor_kind IN ('garam', 'machine')
    LIMIT @max_rows
) AS counted;

-- name: HeldNames :many
-- The things whose rows hold a name containing the text.
SELECT DISTINCT kind, item::text AS item
FROM org_changes
WHERE org_grn = @org_grn AND item IS NOT NULL
  AND (strpos(lower(coalesce(item_name, '')), lower(@needle::text)) > 0
       OR strpos(lower(coalesce(before ->> 'name', '')), lower(@needle)) > 0
       OR strpos(lower(coalesce(after ->> 'name', '')), lower(@needle)) > 0)
ORDER BY kind, item
LIMIT @max_rows;

-- name: ListOpenings :many
-- A person's bot's chat or mailbox opened by its owner or by a personal
-- bot of theirs. Which personal bot is not kept, so a `who` names the
-- owner.
SELECT t.id, t.bot_grn, b.name AS bot_name, b.owner_grn, t.actor, t.target, t.opened_at, t.recorded_at
FROM registered_bot_access_traces t
JOIN registered_bots b ON b.grn = t.bot_grn
WHERE b.org_grn = @org_grn
  AND t.target <> 'credential'
  AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.recorded_at >= sqlc.narg('from_at'))
  AND t.recorded_at < @to_at
  AND (cardinality(@who::text[]) = 0 OR b.owner_grn = ANY(@who))
  AND (@who_kind::text <> 'person' OR t.actor = 'owner')
  AND (@who_kind <> 'bot' OR t.actor <> 'owner')
  AND (NOT @searched::boolean OR b.owner_grn = ANY(@found::text[]) OR t.bot_grn = ANY(@found))
  AND (t.recorded_at < @before_at OR t.recorded_at = @before_at AND (@before_all::boolean OR t.id < @before_id::text))
ORDER BY t.recorded_at DESC, t.id DESC
LIMIT @max_rows;

-- name: OpeningsFull :one
SELECT EXISTS (
    SELECT 1 FROM registered_bots b
    WHERE b.org_grn = @org_grn AND b.trace_full_at IS NOT NULL
      AND (cardinality(@who::text[]) = 0 OR b.owner_grn = ANY(@who))
      AND (NOT @searched::boolean OR b.owner_grn = ANY(@found::text[]) OR b.grn = ANY(@found))
);

-- name: ListCalls :many
-- The calls of connections of an organization under the log's
-- conditions, before a position, newest first (ADR-0477 decision 12).
-- A `who` names the bot, who asked it, who registered it or who allowed
-- the call.
SELECT t.call_id, t.at, t.bot_grn, t.askers, t.connection, t.tool, t.reads, t.allowed_by, t.outcome,
       -- A call ended otherwise may have reached the service before.
       (t.outcome = 'denied' OR t.outcome = 'canceled' AND coalesce(t.reason, '') IN ('blocked', 'person_only'))::boolean AS denied
FROM audit_connection_calls t
LEFT JOIN registered_bots b ON b.grn = t.bot_grn AND b.org_grn = t.org_grn
WHERE t.org_grn = @org_grn
  AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.at >= sqlc.narg('from_at'))
  AND t.at < @to_at
  AND (cardinality(@who::text[]) = 0 OR t.bot_grn = ANY(@who) OR t.askers && @who OR b.owner_grn = ANY(@who)
       OR t.allowed_by = ANY(@who))
  AND (NOT @searched::boolean
       OR t.bot_grn = ANY(@found::text[]) OR t.askers && @found OR b.owner_grn = ANY(@found)
       OR t.connection = ANY(@connections::text[]))
  AND (@result::text = ''
       OR (@result = 'denied') = (t.outcome = 'denied' OR t.outcome = 'canceled' AND coalesce(t.reason, '') IN ('blocked', 'person_only')))
  -- The first of the two is where the index is entered.
  AND t.at <= @before_at
  AND (t.at < @before_at OR @before_all::boolean OR t.call_id < @before_id::uuid)
ORDER BY t.at DESC, t.call_id DESC
LIMIT @max_rows;

-- name: ListStaffReads :many
-- What garam's staff were answered under an organization's grants,
-- before a position, newest first (ADR-0479 decision 12).
SELECT t.id, t.at, t.staff_name, t.item_grn, t.listed
FROM staff_reads t
WHERE t.org_grn = @org_grn
  AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.at >= sqlc.narg('from_at'))
  AND t.at < @to_at
  AND (NOT @searched::boolean OR t.item_grn = ANY(@found::text[])
       OR strpos(lower(t.staff_name), lower(@search_text::text)) > 0)
  -- The first of the two is where the index is entered.
  AND t.at <= @before_at
  AND (t.at < @before_at OR @before_all::boolean OR t.id < @before_id::bigint)
ORDER BY t.at DESC, t.id DESC
LIMIT @max_rows;
