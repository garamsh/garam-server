-- Orders placed in the Store against a published product, and the
-- conversation between the one who ordered and the maker (ADR-0267).
-- An order is placed in the name of the person, of an organization
-- they order for, or of a bot of theirs; there is no payment. Its
-- work is an item of the product's board, and its result is that
-- item's content once it is done.
--
-- The order outlives what it points at: the maker's removal of the
-- product or item leaves the order and what it was called, so the one
-- who ordered keeps their record. The maker organization is the one
-- whose plan counts it; deleting that organization deletes its orders.
CREATE TABLE store_orders (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id     uuid REFERENCES products (id) ON DELETE SET NULL,
    item_id        uuid REFERENCES product_items (id) ON DELETE SET NULL,
    maker_org_grn  text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    product_name   text NOT NULL CHECK (char_length(product_name) BETWEEN 1 AND 200),
    placed_by_grn  text NOT NULL,
    for_kind       text NOT NULL CHECK (for_kind IN ('me', 'organization', 'bot')),
    for_grn        text NOT NULL,
    title          text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    request        text NOT NULL DEFAULT '' CHECK (octet_length(request) <= 131072),
    state          text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'delivered', 'withdrawn')),
    result         text NOT NULL DEFAULT '' CHECK (octet_length(result) <= 131072),
    placed_at      timestamptz NOT NULL DEFAULT now(),
    delivered_at   timestamptz,
    CHECK ((state = 'delivered') = (delivered_at IS NOT NULL))
);

CREATE INDEX store_orders_placed_by_idx ON store_orders (placed_by_grn, placed_at DESC);
CREATE INDEX store_orders_product_idx ON store_orders (product_id, placed_at DESC);
CREATE INDEX store_orders_maker_idx ON store_orders (maker_org_grn, placed_at DESC);
CREATE UNIQUE INDEX store_orders_item_idx ON store_orders (item_id) WHERE item_id IS NOT NULL;

-- One line of an order's conversation: a message from either side, or
-- the orderer's ask for changes to a delivered result.
CREATE TABLE store_order_messages (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id   uuid NOT NULL REFERENCES store_orders (id) ON DELETE CASCADE,
    author_grn text NOT NULL,
    side       text NOT NULL CHECK (side IN ('orderer', 'maker')),
    kind       text NOT NULL CHECK (kind IN ('message', 'change')),
    body       text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 10000),
    at         timestamptz NOT NULL DEFAULT now(),
    CHECK (kind <> 'change' OR side = 'orderer')
);

CREATE INDEX store_order_messages_order_idx ON store_order_messages (order_id, at);
