-- An organization's products, the processes that chain and branch
-- after one another and the items that move along them (ADR-0266).
-- The model is the desktop hub's (ADR-0219 decisions 14 and 15,
-- ADR-0234): a product has a manager, a process an owner, and an item
-- is in one process; a sub-item names its parent. A manager or an
-- owner is a member, a group, or a bot of the organization, kept as a
-- GRN the store checked when it was written, not a foreign key, so a
-- member who leaves leaves the product's names to be changed by an
-- administrator rather than taking the product with them.
--
-- The promotion is what the Store shows of a product once it is
-- published (ADR-0234); the cover image is bytes of a PNG, JPEG, WebP
-- or GIF, never SVG.
CREATE TABLE products (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn            text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    manager_grn        text NOT NULL,
    promotion_title    text NOT NULL DEFAULT '' CHECK (char_length(promotion_title) <= 200),
    promotion_summary  text NOT NULL DEFAULT '' CHECK (char_length(promotion_summary) <= 300),
    promotion_intro    text NOT NULL DEFAULT '' CHECK (octet_length(promotion_intro) <= 131072),
    image_type         text NOT NULL DEFAULT '' CHECK (image_type IN ('', 'image/png', 'image/jpeg', 'image/webp', 'image/gif')),
    image              bytea CHECK (image IS NULL OR octet_length(image) BETWEEN 1 AND 524288),
    published          boolean NOT NULL DEFAULT false,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK ((image IS NULL) = (image_type = ''))
);

CREATE INDEX products_org_idx ON products (org_grn, created_at);
CREATE INDEX products_published_idx ON products (created_at) WHERE published;

CREATE TABLE product_processes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    owner_grn  text NOT NULL,
    position   bigint GENERATED ALWAYS AS IDENTITY
);

CREATE INDEX product_processes_product_idx ON product_processes (product_id, position);

-- The processes after one, in the order its owner named them. A process
-- another names as next is not removed: the store refuses it, and the
-- cascade serves only a product's removal.
CREATE TABLE product_process_next (
    process_id uuid NOT NULL REFERENCES product_processes (id) ON DELETE CASCADE,
    next_id    uuid NOT NULL REFERENCES product_processes (id) ON DELETE CASCADE,
    position   integer NOT NULL,
    PRIMARY KEY (process_id, next_id),
    CHECK (process_id <> next_id)
);

CREATE INDEX product_process_next_next_idx ON product_process_next (next_id);

-- An item is in one process; a process holding an item is not removed.
-- Removing a product takes its items.
CREATE TABLE product_items (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id uuid NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    process_id uuid NOT NULL REFERENCES product_processes (id),
    parent_id  uuid REFERENCES product_items (id) ON DELETE CASCADE,
    title      text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    content    text NOT NULL DEFAULT '' CHECK (octet_length(content) <= 131072),
    state      text NOT NULL CHECK (state IN ('open', 'waiting', 'done')),
    seq        bigint GENERATED ALWAYS AS IDENTITY,
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX product_items_product_idx ON product_items (product_id, seq);
CREATE INDEX product_items_process_idx ON product_items (process_id);
CREATE INDEX product_items_parent_idx ON product_items (parent_id);

-- How an item flowed: from a process, none for its creation, to the
-- processes named, by whom and when. The processes may since have been
-- removed, so they name no row.
CREATE TABLE product_moves (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id      uuid NOT NULL REFERENCES product_items (id) ON DELETE CASCADE,
    from_process uuid,
    to_processes uuid[] NOT NULL,
    actor_grn    text NOT NULL,
    moved_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX product_moves_item_idx ON product_moves (item_id, moved_at);
