-- What of an organization's pages is shared with a team or a project by
-- name, for garam's staff (ADR-0479 decision 11).

-- name: ReachedBy :many
-- Those of things that a page is shared with: by a share of the page, or
-- of one above it with what is under it, where each page on the way that
-- only those listed reach lists it too. A page in the trash, a bot's
-- memory and a task kept as a page are none of them.
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.listed_only, n.reserved, n.trashed_at, 0 AS depth FROM cowork_nodes n
    WHERE n.org_grn = @org_grn AND n.id = @id
    UNION ALL
    SELECT p.id, p.parent_id, p.listed_only, p.reserved, p.trashed_at, up.depth + 1 FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT t.thing::text AS thing FROM unnest(@things::text[]) AS t (thing)
WHERE NOT EXISTS (SELECT 1 FROM up WHERE up.trashed_at IS NOT NULL OR up.reserved = 'memory')
  AND NOT EXISTS (SELECT 1 FROM cowork_tasks k WHERE k.node_id = @id)
  AND EXISTS (SELECT 1 FROM up JOIN cowork_shares s ON s.node_id = up.id
              WHERE s.recipient_grn = t.thing AND (up.depth = 0 OR NOT s.page_only))
  AND NOT EXISTS (SELECT 1 FROM up WHERE up.listed_only AND NOT EXISTS (
      SELECT 1 FROM cowork_shares s WHERE s.node_id = up.id AND s.recipient_grn = t.thing AND (up.depth = 0 OR NOT s.page_only)));

-- name: ReachedPages :many
-- The pages that a team or a project is shared with, as ReachedBy has
-- it, by ID.
WITH RECURSIVE down AS (
    SELECT n.id, (NOT bool_and(s.page_only))::boolean AS under FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
    WHERE s.recipient_grn = @thing AND n.org_grn = @org_grn
    GROUP BY n.id
    UNION
    SELECT c.id, true FROM down JOIN cowork_nodes c ON c.org_grn = @org_grn AND c.parent_id = down.id WHERE down.under
), found AS (
    SELECT DISTINCT w.id FROM down w WHERE w.id > @after::uuid
), up AS (
    SELECT n.id AS page, n.id, n.parent_id, n.listed_only, n.reserved, n.trashed_at, 0 AS depth
    FROM found w JOIN cowork_nodes n ON n.id = w.id
    UNION ALL
    SELECT up.page, p.id, p.parent_id, p.listed_only, p.reserved, p.trashed_at, up.depth + 1 FROM up JOIN cowork_nodes p ON p.id = up.parent_id
), refused AS (
    SELECT up.page FROM up WHERE up.trashed_at IS NOT NULL OR up.reserved = 'memory' OR up.listed_only AND NOT EXISTS (
        SELECT 1 FROM cowork_shares s WHERE s.node_id = up.id AND s.recipient_grn = @thing AND (up.depth = 0 OR NOT s.page_only))
)
SELECT n.id, n.kind, n.title, n.title_sealed, n.key_version
FROM up JOIN cowork_nodes n ON n.id = up.page
WHERE up.depth = 0 AND NOT EXISTS (SELECT 1 FROM refused WHERE refused.page = n.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_tasks k WHERE k.node_id = n.id)
ORDER BY n.id LIMIT @most;
