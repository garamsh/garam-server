-- name: InsertProduct :one
INSERT INTO products (org_grn, name, manager_grn) VALUES (@org_grn, @name, @manager_grn) RETURNING id;

-- name: ListProducts :many
SELECT p.id, p.org_grn, p.name, p.manager_grn, p.promotion_title, p.promotion_summary, p.promotion_intro,
       p.image_type, p.kind, p.duration_hours, (p.image IS NOT NULL)::boolean AS has_image, p.published, p.created_at,
       (SELECT count(*) FROM product_processes x WHERE x.product_id = p.id)::int AS processes,
       (SELECT count(*) FROM product_items i WHERE i.product_id = p.id AND i.state <> 'done')::int AS open_items
FROM products p
WHERE p.org_grn = @org_grn
ORDER BY p.created_at, p.id
LIMIT @max;

-- name: GetProduct :one
SELECT p.id, p.org_grn, p.name, p.manager_grn, p.promotion_title, p.promotion_summary, p.promotion_intro,
       p.image_type, p.kind, p.duration_hours, (p.image IS NOT NULL)::boolean AS has_image, p.published, p.created_at,
       (SELECT count(*) FROM product_processes x WHERE x.product_id = p.id)::int AS processes,
       (SELECT count(*) FROM product_items i WHERE i.product_id = p.id AND i.state <> 'done')::int AS open_items
FROM products p
WHERE p.org_grn = @org_grn AND p.id = @id;

-- name: LockProduct :one
SELECT published FROM products WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: UpdateProduct :execrows
UPDATE products SET name = @name, manager_grn = @manager_grn, updated_at = now()
WHERE org_grn = @org_grn AND id = @id;

-- name: UpdatePromotion :exec
UPDATE products
SET promotion_title = @title, promotion_summary = @summary, promotion_intro = @intro,
    image_type = @image_type, image = sqlc.narg('image'), kind = @kind, duration_hours = @duration_hours, updated_at = now()
WHERE org_grn = @org_grn AND id = @id;

-- name: SetPublished :exec
UPDATE products SET published = @published, updated_at = now() WHERE org_grn = @org_grn AND id = @id;

-- name: DeleteProduct :execrows
DELETE FROM products WHERE org_grn = @org_grn AND id = @id;

-- name: ProductImage :one
SELECT image_type, image FROM products WHERE org_grn = @org_grn AND id = @id AND image IS NOT NULL;

-- name: ResolvesParticipant :one
SELECT (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = @org_grn AND m.user_grn = @who)
 OR EXISTS (SELECT 1 FROM groups g WHERE g.org_grn = @org_grn AND g.grn = @who)
 OR EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = @org_grn AND a.grn = @who)
 OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = @org_grn AND b.grn = @who AND b.state = 'active')
)::boolean AS found;

-- name: ProductProcesses :many
SELECT id, product_id, name, owner_grn FROM product_processes WHERE product_id = @product_id ORDER BY position;

-- name: ProductProcessNext :many
SELECT n.process_id, n.next_id FROM product_process_next n
JOIN product_processes p ON p.id = n.process_id
WHERE p.product_id = @product_id ORDER BY n.process_id, n.position;

-- name: GetProcess :one
SELECT p.id, p.product_id, p.name, p.owner_grn FROM product_processes p
JOIN products x ON x.id = p.product_id
WHERE x.org_grn = @org_grn AND p.id = @id;

-- name: InsertProcess :one
INSERT INTO product_processes (product_id, name, owner_grn) VALUES (@product_id, @name, @owner_grn) RETURNING id;

-- name: UpdateProcess :exec
UPDATE product_processes SET name = @name, owner_grn = @owner_grn WHERE id = @id;

-- name: ClearNext :exec
DELETE FROM product_process_next WHERE process_id = @process_id;

-- name: InsertNext :exec
INSERT INTO product_process_next (process_id, next_id, position) VALUES (@process_id, @next_id, @position);

-- name: CountProcessesOf :one
SELECT count(*)::int FROM product_processes WHERE product_id = @product_id AND id = ANY(@ids::uuid[]);

-- name: DeleteProcess :exec
DELETE FROM product_processes WHERE id = @id;

-- name: ProcessInUse :one
SELECT (EXISTS (SELECT 1 FROM product_items i WHERE i.process_id = @id)
     OR EXISTS (SELECT 1 FROM product_process_next n WHERE n.next_id = @id))::boolean AS in_use;

-- name: ProductItems :many
SELECT id, product_id, process_id, parent_id, title, content, state, changed_at, content_sealed, key_version
FROM product_items WHERE product_id = @product_id ORDER BY seq LIMIT @max;

-- name: InsertItem :one
INSERT INTO product_items (id, product_id, process_id, title, content, content_sealed, key_version, state)
VALUES (@id, @product_id, @process_id, @title, @content, sqlc.narg('content_sealed'), @key_version, 'open') RETURNING changed_at;

-- name: GetItem :one
SELECT i.id, i.product_id, i.process_id, i.parent_id, i.title, i.content, i.state, i.changed_at, i.content_sealed, i.key_version
FROM product_items i JOIN products p ON p.id = i.product_id
WHERE p.org_grn = @org_grn AND i.id = @id;

-- name: LockItem :one
SELECT i.id, i.product_id, i.process_id, i.parent_id, i.title, i.content, i.state, i.changed_at, i.content_sealed, i.key_version
FROM product_items i WHERE i.id = @id FOR UPDATE;

-- name: LockSiblings :many
SELECT id, product_id, process_id, parent_id, title, content, state, changed_at, content_sealed, key_version
FROM product_items WHERE parent_id = @parent_id ORDER BY seq FOR UPDATE;

-- name: UpdateItemText :exec
UPDATE product_items SET title = @title, content = @content, content_sealed = sqlc.narg('content_sealed'), key_version = @key_version, changed_at = now()
WHERE id = @id;

-- name: UpsertItem :exec
INSERT INTO product_items (id, product_id, process_id, parent_id, title, content, content_sealed, key_version, state, changed_at)
VALUES (@id, @product_id, @process_id, sqlc.narg('parent_id'), @title, @content, sqlc.narg('content_sealed'), @key_version, @state, @changed_at)
ON CONFLICT (id) DO UPDATE SET process_id = EXCLUDED.process_id, state = EXCLUDED.state, changed_at = EXCLUDED.changed_at;

-- name: InsertMove :exec
INSERT INTO product_moves (id, item_id, from_process, to_processes, actor_grn, moved_at)
VALUES (@id, @item_id, sqlc.narg('from_process'), @to_processes::uuid[], @actor_grn, @moved_at);

-- name: IsOrContains :one
SELECT (@party::text = @who::text OR EXISTS (
    SELECT 1 FROM group_members gm JOIN groups g ON g.grn = gm.group_grn
    WHERE g.org_grn = @org_grn AND g.grn = @party::text AND gm.member_grn = @who::text
))::boolean AS acts;

-- name: ProcessParties :one
SELECT p.manager_grn, x.owner_grn FROM product_processes x JOIN products p ON p.id = x.product_id
WHERE p.org_grn = @org_grn AND x.id = @id;

-- name: ItemParties :one
SELECT p.manager_grn, x.owner_grn FROM product_items i
JOIN product_processes x ON x.id = i.process_id
JOIN products p ON p.id = i.product_id
WHERE p.org_grn = @org_grn AND i.id = @id;

-- name: Catalogue :many
SELECT p.id, p.org_grn, o.name AS org_name, p.name, p.manager_grn, p.promotion_title, p.promotion_summary, p.promotion_intro,
       p.image_type, p.kind, p.duration_hours, (p.image IS NOT NULL)::boolean AS has_image, p.published, p.created_at,
       (SELECT count(*) FROM product_processes x WHERE x.product_id = p.id)::int AS processes,
       (SELECT count(*) FROM product_items i WHERE i.product_id = p.id AND i.state <> 'done')::int AS open_items
FROM products p JOIN orgs o ON o.grn = p.org_grn
WHERE p.published
  AND (@kind::text = '' OR p.kind = @kind::text)
  AND (@query::text = ''
       OR position(lower(@query::text) in lower(p.promotion_title)) > 0
       OR position(lower(@query::text) in lower(p.promotion_summary)) > 0
       OR position(lower(@query::text) in lower(o.name)) > 0)
ORDER BY p.created_at DESC, p.id
LIMIT @max;

-- name: Offered :one
SELECT p.id, p.org_grn, o.name AS org_name, p.name, p.manager_grn, p.promotion_title, p.promotion_summary, p.promotion_intro,
       p.image_type, p.kind, p.duration_hours, (p.image IS NOT NULL)::boolean AS has_image, p.published, p.created_at,
       (SELECT count(*) FROM product_processes x WHERE x.product_id = p.id)::int AS processes,
       (SELECT count(*) FROM product_items i WHERE i.product_id = p.id AND i.state <> 'done')::int AS open_items
FROM products p JOIN orgs o ON o.grn = p.org_grn
WHERE p.published AND p.id = @id;

-- name: OfferedImage :one
SELECT image_type, image FROM products WHERE published AND id = @id AND image IS NOT NULL;

-- name: OwnsBot :one
SELECT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = @bot AND b.owner_grn = @owner AND b.state = 'active')::boolean AS owns;

-- name: HoldOrderer :execrows
-- Whose key an order's words are written under, held until the order is
-- in. The deleting of them holds the row before it looks for their
-- orders, so an order that is in by then is found, and a later one finds
-- nobody here.
SELECT 1 FROM users WHERE grn = @owner FOR KEY SHARE;

-- name: HoldOrderingOrg :execrows
-- As HoldOrderer, of the organization whose bot orders.
SELECT 1 FROM orgs WHERE grn = @owner FOR KEY SHARE;

-- name: LockPublished :one
SELECT id, org_grn, name FROM products WHERE published AND id = @id FOR SHARE;

-- name: InsertOrder :one
INSERT INTO store_orders (id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, request_sealed, result_sealed, key_version)
VALUES (@id, @product_id, @item_id, @maker_org_grn, @product_name, @placed_by_grn, @for_kind, @for_grn, @title, @request,
        sqlc.narg('request_sealed'), sqlc.narg('result_sealed'), @key_version)
RETURNING id, placed_at;

-- name: LockOrderPlacing :exec
-- Placements by one person against one maker wait on each other under the
-- key "maker/person", and placements against one maker under the key
-- "maker", so the counts below are the counts the insert follows and two
-- placements cannot both pass a limit.
SELECT pg_advisory_xact_lock(hashtextextended('store_orders/' || @key::text, 0));

-- name: OrderLimits :one
SELECT orders_per_month, orders_per_person_day, bot_hours_per_month FROM orgs WHERE grn = @org_grn;

-- name: SetOrderLimits :execrows
UPDATE orgs SET orders_per_month = @orders_per_month, orders_per_person_day = @orders_per_person_day, bot_hours_per_month = @bot_hours_per_month WHERE grn = @org_grn;

-- name: CountReceivedSince :one
SELECT count(*)::int FROM store_orders WHERE maker_org_grn = @org_grn::text AND placed_at >= @since;

-- name: BotSecondsBetween :one
-- The seconds the maker's items spent at a process a bot of the maker
-- owns, inside [since, until). An item is at a process from the move that
-- reached it to the move that left it; one not yet left is there until
-- now, or until it was last changed once it is done. A move at the same
-- instant as the one that reached the process leaves it, a stay of no
-- time, and the move that reached it never leaves it; a move that leaves
-- another process does not leave this one. product_moves_item_idx
-- (item_id, moved_at) serves the subquery.
SELECT COALESCE(sum(GREATEST(0, EXTRACT(EPOCH FROM
         LEAST(COALESCE(l.left_at, CASE WHEN l.state = 'done' THEN l.changed_at ELSE now() END), @until::timestamptz)
         - GREATEST(l.entered, @since::timestamptz)))), 0)::bigint AS seconds
FROM (
  SELECT mv.moved_at AS entered, i.state, i.changed_at,
         (SELECT min(x.moved_at) FROM product_moves x
           WHERE x.item_id = mv.item_id AND x.from_process = t.pid AND x.moved_at >= mv.moved_at AND x.id <> mv.id) AS left_at
  FROM store_orders o
  JOIN product_items i ON i.id = o.item_id
  JOIN product_moves mv ON mv.item_id = o.item_id
  CROSS JOIN LATERAL unnest(mv.to_processes) AS t(pid)
  JOIN product_processes p ON p.id = t.pid
  WHERE o.maker_org_grn = @org_grn::text
    AND (p.owner_grn IN (SELECT b.grn FROM registered_bots b WHERE b.org_grn = @org_grn)
      OR p.owner_grn IN (SELECT a.grn FROM bots a WHERE a.org_grn = @org_grn))
) l;

-- name: CountOrdersOfOthers :one
SELECT count(*)::int FROM store_orders o
WHERE o.maker_org_grn = @org_grn::text AND NOT order_is_makers_own(@org_grn::text, o.for_kind, o.for_grn);

-- name: CountPlacedSince :one
SELECT count(*)::int FROM store_orders WHERE placed_by_grn = @placed_by AND maker_org_grn = @maker_org::text AND placed_at >= @since;

-- name: PlacedOrders :many
SELECT id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, state, result, placed_at, delivered_at, deleted_maker, request_sealed, result_sealed, key_version, with_maker
FROM store_orders WHERE placed_by_grn = @placed_by ORDER BY placed_at DESC, id LIMIT @max;

-- name: ReceivedOrders :many
SELECT id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, state, result, placed_at, delivered_at, deleted_maker, request_sealed, result_sealed, key_version, with_maker
FROM store_orders
WHERE maker_org_grn = @org_grn::text AND (sqlc.narg('product_id')::uuid IS NULL OR product_id = sqlc.narg('product_id')::uuid)
ORDER BY placed_at DESC, id LIMIT @max;

-- name: GetOrder :one
SELECT id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, state, result, placed_at, delivered_at, deleted_maker, request_sealed, result_sealed, key_version, with_maker
FROM store_orders WHERE id = @id;

-- name: LockOrder :one
SELECT id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, state, result, placed_at, delivered_at, deleted_maker, request_sealed, result_sealed, key_version, with_maker
FROM store_orders WHERE id = @id FOR UPDATE;

-- name: OrderSteps :many
SELECT m.moved_at,
       COALESCE((SELECT array_agg(x.name ORDER BY array_position(m.to_processes, x.id))
                 FROM product_processes x WHERE x.id = ANY (m.to_processes)), '{}')::text[] AS names
FROM store_orders o JOIN product_moves m ON m.item_id = o.item_id
WHERE o.id = @id ORDER BY m.moved_at, m.id;

-- name: InsertOrderMessage :one
INSERT INTO store_order_messages (id, order_id, author_grn, side, kind, body, body_sealed, key_version)
VALUES (@id, @order_id, @author_grn, @side, @kind, @body, sqlc.narg('body_sealed'), @key_version) RETURNING at;

-- name: OrderMessages :many
SELECT m.id, m.author_grn, m.side, m.kind, m.body, m.body_sealed, m.key_version, m.at, o.placed_by_grn, o.maker_org_grn, o.with_maker
FROM store_order_messages m JOIN store_orders o ON o.id = m.order_id
WHERE m.order_id = @order_id ORDER BY m.at, m.id LIMIT @max;

-- name: LeaveToMakerWhereGone :execrows
-- An order whose orderer is gone, and was nobody's yet to seal for.
UPDATE store_orders SET with_maker = true
WHERE id = @id AND NOT with_maker AND key_version = 0 AND maker_org_grn IS NOT NULL AND orderer_is_gone(placed_by_grn);

-- name: HoldOrdersOf :many
-- Every order the deleting of owner touches, held in one order: those
-- whose words are under its key, and those it is the maker of, which its
-- row's trigger holds again. Held apart, two that ordered of each other
-- would each wait for the other. sealed is that a word of it is.
SELECT id, maker_org_grn, with_maker,
    (key_version > 0 OR EXISTS (SELECT 1 FROM store_order_messages m WHERE m.order_id = store_orders.id AND m.key_version > 0))::boolean AS sealed
FROM store_orders
WHERE order_key_owner(placed_by_grn, maker_org_grn, with_maker) = @owner::text OR maker_org_grn = @owner::text
ORDER BY id FOR UPDATE;

-- name: DeleteOrders :exec
DELETE FROM store_orders WHERE id = ANY(@ids::uuid[]);

-- name: LeaveOrder :exec
UPDATE store_orders SET request = @request, request_sealed = sqlc.narg('request_sealed'), result = @result, result_sealed = sqlc.narg('result_sealed'),
    key_version = @key_version, with_maker = true
WHERE id = @id;

-- name: MessagesToLeave :many
SELECT id, body, body_sealed, key_version FROM store_order_messages
WHERE order_id = @order_id AND id > @after ORDER BY id LIMIT @max;

-- name: LeaveMessage :exec
UPDATE store_order_messages SET body = @body, body_sealed = sqlc.narg('body_sealed'), key_version = @key_version WHERE id = @id;

-- name: DeleteOrderMessage :exec
DELETE FROM store_order_messages WHERE id = @id;

-- name: LockOpenOrderOfItem :one
SELECT id, product_id, item_id, maker_org_grn, product_name, placed_by_grn, for_kind, for_grn, title, request, state, result, placed_at, delivered_at, deleted_maker, request_sealed, result_sealed, key_version, with_maker
FROM store_orders WHERE item_id = @item_id AND state = 'open' FOR UPDATE;

-- name: DeliverOrder :exec
UPDATE store_orders SET state = 'delivered', request = @request, request_sealed = sqlc.narg('request_sealed'),
    result = @result, result_sealed = sqlc.narg('result_sealed'), key_version = @key_version, delivered_at = now()
WHERE id = @id;

-- name: ReopenOrder :exec
UPDATE store_orders SET state = 'open', delivered_at = NULL WHERE id = @id;

-- name: WithdrawOrder :exec
UPDATE store_orders SET state = 'withdrawn' WHERE id = @id;

-- name: ReopenItem :exec
UPDATE product_items SET state = 'open', changed_at = now() WHERE id = @id AND state = 'done';

-- name: LastSides :many
SELECT DISTINCT ON (order_id) order_id, side FROM store_order_messages
WHERE order_id = ANY (@ids::uuid[]) ORDER BY order_id, at DESC, id DESC;

-- name: MakerCounts :one
SELECT (SELECT count(*) FROM products p WHERE p.org_grn = @org_grn AND p.published)::int AS products,
       (SELECT count(*) FROM org_members m WHERE m.org_grn = @org_grn)::int AS people,
       (SELECT count(*) FROM registered_bots b WHERE b.org_grn = @org_grn AND b.state = 'active')::int AS bots;

-- name: LockStagedFiles :exec
-- One person's uploads wait on each other, so the count below is the
-- count the insert follows and two uploads cannot both pass the cap.
SELECT pg_advisory_xact_lock(hashtextextended('store_files/' || @owner::text, 0));

-- name: DeleteStagedFiles :exec
DELETE FROM store_files WHERE order_id IS NULL AND created_at < now() - make_interval(secs => @ttl_seconds::int);

-- name: CountStagedFiles :one
SELECT count(*)::int FROM store_files WHERE order_id IS NULL AND owner_grn = @owner;

-- name: InsertStagedFile :one
INSERT INTO store_files (owner_grn, role, name, media_type, size, data)
VALUES (@owner, 'attachment', @name, @media_type, @size, @data)
RETURNING id, created_at;

-- name: AttachStagedFile :execrows
UPDATE store_files SET order_id = @order_id
WHERE id = @id AND order_id IS NULL AND owner_grn = @owner AND role = 'attachment';

-- name: OrderFiles :many
SELECT id, role, name, media_type, size, created_at FROM store_files
WHERE order_id = @order_id ORDER BY created_at, id;

-- name: OrderFile :one
SELECT id, role, name, media_type, size, created_at, data FROM store_files
WHERE order_id = @order_id AND id = @id;

-- name: CountOrderFiles :one
SELECT count(*)::int FROM store_files WHERE order_id = @order_id AND role = @role;

-- name: InsertResultFile :one
INSERT INTO store_files (order_id, owner_grn, role, name, media_type, size, data)
VALUES (@order_id, @owner, 'result', @name, @media_type, @size, @data)
RETURNING id, created_at;

-- name: DeleteResultFile :execrows
DELETE FROM store_files WHERE order_id = @order_id AND id = @id AND role = 'result';
