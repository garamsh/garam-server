-- What of an organization's pages is shared with a team or a project by
-- name, for garam's staff (ADR-0479 decision 11).

-- name: ReachedBy :many
-- Those of things that a page is shared with: by the scope that decides
-- it, or by a share of the page alone that the list of the page itself
-- or no list holds back. A page in the trash, a bot's memory and a task
-- kept as a page are none of them.
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.reserved, n.trashed_at FROM cowork_nodes n
    WHERE n.org_grn = @org_grn AND n.id = @id
    UNION ALL
    SELECT p.id, p.parent_id, p.reserved, p.trashed_at FROM up JOIN cowork_nodes p ON p.id = up.parent_id
), decided AS (
    SELECT d.id, d.scope FROM cowork_nodes n JOIN cowork_nodes d ON d.id = cowork_deciding_page(n.id) WHERE n.id = @id
)
SELECT t.thing::text AS thing FROM unnest(@things::text[]) AS t (thing)
WHERE EXISTS (SELECT 1 FROM up)
  AND NOT EXISTS (SELECT 1 FROM up WHERE up.trashed_at IS NOT NULL OR up.reserved = 'memory')
  AND NOT EXISTS (SELECT 1 FROM cowork_tasks k WHERE k.node_id = @id)
  AND (EXISTS (SELECT 1 FROM decided d JOIN cowork_shares s ON s.node_id = d.id WHERE s.recipient_grn = t.thing AND NOT s.page_only)
    OR EXISTS (SELECT 1 FROM cowork_shares s WHERE s.node_id = @id AND s.recipient_grn = t.thing AND s.page_only
               AND NOT EXISTS (SELECT 1 FROM decided d WHERE d.scope = 'listed' AND d.id <> @id)));

-- name: ReachedPages :many
-- The pages that a team or a project is shared with, as ReachedBy has
-- it, by ID.
WITH RECURSIVE down AS (
    SELECT n.id, true AS under FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
    WHERE s.recipient_grn = @thing AND n.org_grn = @org_grn AND NOT s.page_only
    UNION
    SELECT n.id, false FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
    WHERE s.recipient_grn = @thing AND n.org_grn = @org_grn AND s.page_only
      AND NOT EXISTS (SELECT 1 FROM cowork_nodes d WHERE d.id = cowork_deciding_page(n.id) AND d.scope = 'listed' AND d.id <> n.id)
    UNION
    SELECT c.id, true FROM down JOIN cowork_nodes c ON c.org_grn = @org_grn AND c.parent_id = down.id WHERE down.under AND c.scope IS NULL
), found AS (
    SELECT DISTINCT w.id FROM down w WHERE w.id > @after::uuid
), up AS (
    SELECT n.id AS page, n.id, n.parent_id, n.reserved, n.trashed_at FROM found w JOIN cowork_nodes n ON n.id = w.id
    UNION ALL
    SELECT up.page, p.id, p.parent_id, p.reserved, p.trashed_at FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT n.id, n.kind, n.title, n.title_sealed, n.key_version
FROM found w JOIN cowork_nodes n ON n.id = w.id
WHERE NOT EXISTS (SELECT 1 FROM up WHERE up.page = n.id AND (up.trashed_at IS NOT NULL OR up.reserved = 'memory'))
  AND NOT EXISTS (SELECT 1 FROM cowork_tasks k WHERE k.node_id = n.id)
ORDER BY n.id LIMIT @most;
