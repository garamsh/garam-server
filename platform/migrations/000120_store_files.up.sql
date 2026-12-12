-- What the Store shows of a product beyond its words, and the files an
-- order carries (ADR-0275).
--
-- A product has a kind, which the Store's filter reads, and a duration:
-- the hours it usually takes, 0 where its maker states none.
ALTER TABLE products
    ADD COLUMN kind text NOT NULL DEFAULT 'other'
        CHECK (kind IN ('code', 'docs', 'design', 'ops', 'other')),
    ADD COLUMN duration_hours integer NOT NULL DEFAULT 0
        CHECK (duration_hours BETWEEN 0 AND 8760);

CREATE INDEX products_kind_idx ON products (kind, created_at) WHERE published;

-- A file kept for an order: a document its orderer attached when they
-- placed it, or a result file its maker handed over. The bytes live in
-- the database the platform is configured with, as a cover's do. A file
-- an orderer uploaded and has not yet placed an order with has no order
-- and waits as the uploader's; a cleanup takes it after an hour.
CREATE TABLE store_files (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id   uuid REFERENCES store_orders (id) ON DELETE CASCADE,
    owner_grn  text NOT NULL,
    role       text NOT NULL CHECK (role IN ('attachment', 'result')),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    media_type text NOT NULL CHECK (char_length(media_type) BETWEEN 1 AND 127),
    size       integer NOT NULL CHECK (size BETWEEN 1 AND 8388608),
    data       bytea NOT NULL CHECK (octet_length(data) = size),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (order_id IS NOT NULL OR role = 'attachment')
);

CREATE INDEX store_files_order_idx ON store_files (order_id, created_at) WHERE order_id IS NOT NULL;
CREATE INDEX store_files_staged_idx ON store_files (owner_grn, created_at) WHERE order_id IS NULL;
