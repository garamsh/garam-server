-- Every Cowork node becomes a page whose properties make it an item
-- (ADR-0356 decisions 1, 2, 10 and 11, the reshape). One transaction.
--
-- A drawer becomes a page whose sheet holds its fields, each given an ID
-- ('p' and nine characters of the drawer's ID and the field's place), the
-- options of a select each given one ('o' and its place), and whose views
-- are its view with the other two behind it, a list becoming a table. A
-- schedule and a to-do become pages whose built-in properties hold what
-- their columns held, and a to-do's runs move to cowork_runs. A value
-- keyed by a field's name is rekeyed by the field's ID, a date becoming
-- {"start": ...} and a select's value the ID of its option. A value no
-- field of the parent names keeps its key behind a "~", which no ID
-- carries, so history keeps what it held. The parent comes from the path,
-- the title from the last name, and the position from the order by name.
-- A node under .trash goes back under the drawer it left, or the top,
-- marked trashed at its last change together with what lies under it,
-- and .trash is deleted. Versions are reshaped the same way, a version
-- standing under the parent its old path names while that node exists.
--
-- A drawer's default type has no place in a model without types and is
-- not carried; the way down makes it "page".
--
-- Every column ADR-0356 decision 7 seals is added beside its plaintext
-- one, empty, and every row starts at key version 0. Sealing is Go's, so
-- a plaintext column that decision 7 empties may now hold nothing: the
-- checks that forbade an empty comment, message, name or media type of a
-- copy go. Migration 000128's index over the body and the search index of
-- 000123 go, since no index holds a title or a body.

-- The sheet of a drawer, from its drawer.
CREATE FUNCTION pg_temp.cowork_sheet(d jsonb, node uuid) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT jsonb_build_object(
        'properties', coalesce((
            SELECT jsonb_agg(
                jsonb_build_object('id', 'p' || substr(md5(node::text || ':' || f.ord), 1, 9),
                                   'name', f.field ->> 'name', 'kind', f.field ->> 'kind')
                || CASE WHEN f.field ->> 'kind' = 'select' THEN jsonb_build_object('options', coalesce((
                       SELECT jsonb_agg(jsonb_build_object('id', 'o' || o.ord, 'name', o.v, 'color', 'gray') ORDER BY o.ord)
                       FROM jsonb_array_elements_text(f.field -> 'options') WITH ORDINALITY AS o (v, ord)), '[]'::jsonb))
                   ELSE '{}'::jsonb END
                ORDER BY f.ord)
            FROM jsonb_array_elements(d -> 'fields') WITH ORDINALITY AS f (field, ord)), '[]'::jsonb),
        'views', CASE d ->> 'view'
            WHEN 'board' THEN jsonb_build_array(
                '{"id":"board","name":"board","layout":"board","filter":[],"sort":[],"groupBy":"status"}'::jsonb,
                '{"id":"table","name":"table","layout":"table","filter":[],"sort":[]}'::jsonb,
                '{"id":"calendar","name":"calendar","layout":"calendar","filter":[],"sort":[],"dateBy":"when"}'::jsonb)
            WHEN 'calendar' THEN jsonb_build_array(
                '{"id":"calendar","name":"calendar","layout":"calendar","filter":[],"sort":[],"dateBy":"when"}'::jsonb,
                '{"id":"table","name":"table","layout":"table","filter":[],"sort":[]}'::jsonb,
                '{"id":"board","name":"board","layout":"board","filter":[],"sort":[],"groupBy":"status"}'::jsonb)
            ELSE jsonb_build_array(
                '{"id":"table","name":"table","layout":"table","filter":[],"sort":[]}'::jsonb,
                '{"id":"board","name":"board","layout":"board","filter":[],"sort":[],"groupBy":"status"}'::jsonb,
                '{"id":"calendar","name":"calendar","layout":"calendar","filter":[],"sort":[],"dateBy":"when"}'::jsonb)
            END)
        || CASE WHEN coalesce(d ->> 'template', '') <> '' THEN jsonb_build_object('template', d ->> 'template') ELSE '{}'::jsonb END
$$;

-- A node's values by the field names of the drawer d (the node whose ID
-- is node), by property ID.
CREATE FUNCTION pg_temp.cowork_rekey(props jsonb, d jsonb, node uuid) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT coalesce(jsonb_object_agg(x.k, x.v), '{}'::jsonb)
    FROM (
        SELECT CASE WHEN f.ord IS NULL OR (f.field ->> 'kind' = 'select' AND o.ord IS NULL) THEN '~' || kv.key
                    ELSE 'p' || substr(md5(node::text || ':' || f.ord), 1, 9) END AS k,
               CASE f.field ->> 'kind'
                   WHEN 'date' THEN jsonb_build_object('start', kv.value)
                   WHEN 'select' THEN CASE WHEN o.ord IS NULL THEN kv.value ELSE to_jsonb('o' || o.ord) END
                   ELSE kv.value END AS v
        FROM jsonb_each(props) AS kv
        LEFT JOIN LATERAL (
            SELECT ff.field, ff.ord FROM jsonb_array_elements(d -> 'fields') WITH ORDINALITY AS ff (field, ord)
            WHERE ff.field ->> 'name' = kv.key LIMIT 1) AS f ON true
        LEFT JOIN LATERAL (
            SELECT oo.ord FROM jsonb_array_elements_text(f.field -> 'options') WITH ORDINALITY AS oo (v, ord)
            WHERE oo.v = kv.value #>> '{}' LIMIT 1) AS o ON true
    ) AS x
$$;

-- What a schedule's and a to-do's columns held, as built-in properties.
CREATE FUNCTION pg_temp.cowork_builtins(sch jsonb, td jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT coalesce(CASE WHEN sch IS NOT NULL THEN
               jsonb_build_object('when', jsonb_strip_nulls(jsonb_build_object('start', sch -> 'start', 'end', sch -> 'end')))
               || CASE WHEN jsonb_array_length(coalesce(sch -> 'attendees', '[]'::jsonb)) > 0
                       THEN jsonb_build_object('attendees', sch -> 'attendees') ELSE '{}'::jsonb END
               || CASE WHEN coalesce(sch ->> 'room', '') <> ''
                       THEN jsonb_build_object('room', sch -> 'room') ELSE '{}'::jsonb END
           END, '{}'::jsonb)
        || coalesce(CASE WHEN td IS NOT NULL THEN
               jsonb_build_object('status', td -> 'status', 'accountable', td -> 'accountable')
               || CASE WHEN coalesce(td ->> 'assignee', '') <> ''
                       THEN jsonb_build_object('assignee', td -> 'assignee') ELSE '{}'::jsonb END
               || CASE WHEN coalesce(td ->> 'due', '') <> ''
                       THEN jsonb_build_object('due', jsonb_build_object('start', td -> 'due')) ELSE '{}'::jsonb END
           END, '{}'::jsonb)
$$;

-- A to-do's runs, one row each, the oldest first by seq. A run's note is
-- sealed with the rest (decision 7) and sealed bytes count with it.
CREATE TABLE cowork_runs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    node_id     uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    seq         integer NOT NULL CHECK (seq >= 1),
    bot         text NOT NULL,
    at          timestamptz NOT NULL,
    outcome     text NOT NULL CHECK (outcome IN ('done', 'failed')),
    note        text NOT NULL DEFAULT '' CHECK (octet_length(note) <= 4000),
    note_sealed bytea,
    key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    UNIQUE (node_id, seq)
);

INSERT INTO cowork_runs (node_id, seq, bot, at, outcome, note)
SELECT n.id, r.ord, r.run ->> 'bot', (r.run ->> 'at')::timestamptz, r.run ->> 'outcome', coalesce(r.run ->> 'note', '')
FROM cowork_nodes n, jsonb_array_elements(n.todo -> 'runs') WITH ORDINALITY AS r (run, ord)
WHERE n.todo IS NOT NULL;

-- The page columns, beside the old ones until the old ones are read.
ALTER TABLE cowork_nodes
    DROP CONSTRAINT cowork_nodes_type_check,
    DROP CONSTRAINT cowork_nodes_name_check,
    ADD COLUMN parent_id         uuid REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    ADD COLUMN position          text COLLATE "C",
    ADD COLUMN sheet             jsonb,
    ADD COLUMN trashed_at        timestamptz,
    ADD COLUMN links             text[] NOT NULL DEFAULT '{}',
    ADD COLUMN title_sealed      bytea,
    ADD COLUMN body_sealed       bytea,
    ADD COLUMN properties_sealed bytea,
    ADD COLUMN sheet_sealed      bytea,
    ADD COLUMN links_sealed      bytea,
    ADD COLUMN key_version       integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_nodes RENAME COLUMN name TO title;
ALTER TABLE cowork_nodes RENAME COLUMN type TO kind;

-- Search indexes over plaintext go before the columns they read change.
DROP INDEX cowork_nodes_search_idx;
ALTER TABLE cowork_nodes DROP COLUMN search;

UPDATE cowork_nodes SET links = cowork_node_links(body);
DROP INDEX cowork_nodes_links_idx;
DROP FUNCTION cowork_node_links(text);

-- Versions keep the page's new columns beside the old, read from the
-- old path while it is there.
ALTER TABLE cowork_node_versions
    ADD COLUMN title             text,
    ADD COLUMN parent_id         uuid,
    ADD COLUMN sheet             jsonb,
    ADD COLUMN title_sealed      bytea,
    ADD COLUMN body_sealed       bytea,
    ADD COLUMN properties_sealed bytea,
    ADD COLUMN sheet_sealed      bytea,
    ADD COLUMN key_version       integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

UPDATE cowork_node_versions v
SET title = substring(v.path FROM '[^/]*$'),
    parent_id = (SELECT p.id FROM cowork_nodes n
                 JOIN cowork_nodes p ON p.org_grn = n.org_grn AND p.path = regexp_replace(v.path, '/?[^/]*$', '')
                 WHERE n.id = v.node_id AND p.reserved IS DISTINCT FROM 'trash'),
    sheet = CASE WHEN v.drawer IS NOT NULL THEN pg_temp.cowork_sheet(v.drawer, v.node_id) END;

UPDATE cowork_node_versions v
SET properties = pg_temp.cowork_rekey(v.properties, p.drawer, p.id) || pg_temp.cowork_builtins(v.schedule, v.todo)
FROM cowork_nodes p
WHERE p.id = v.parent_id;

UPDATE cowork_node_versions v
SET properties = pg_temp.cowork_rekey(v.properties, NULL, NULL) || pg_temp.cowork_builtins(v.schedule, v.todo)
WHERE v.parent_id IS NULL;

-- The sheet of a drawer.
UPDATE cowork_nodes SET sheet = pg_temp.cowork_sheet(drawer, id) WHERE kind = 'drawer';

-- The parent of each node, then the trash: a node trashed from a drawer
-- goes back under it, and what lay under it is trashed with it.
UPDATE cowork_nodes n SET parent_id = p.id
FROM cowork_nodes p
WHERE n.parent <> '' AND p.org_grn = n.org_grn AND p.path = n.parent;

UPDATE cowork_nodes d SET trashed_at = r.changed_at
FROM cowork_nodes r
WHERE r.parent = '.trash' AND d.org_grn = r.org_grn
  AND (d.id = r.id OR left(d.path, length(r.path) + 1) = r.path || '/');

UPDATE cowork_nodes r
SET parent_id = (SELECT p.id FROM cowork_nodes p
                 WHERE p.org_grn = r.org_grn AND r.trashed_from <> '' AND p.path = r.trashed_from
                   AND p.kind = 'drawer' AND p.trashed_at IS NULL)
WHERE r.parent = '.trash';

-- The values: a node's by the fields of its parent, then what its
-- schedule or to-do held.
UPDATE cowork_nodes n
SET properties = pg_temp.cowork_rekey(n.properties, p.drawer, p.id) || pg_temp.cowork_builtins(n.schedule, n.todo)
FROM cowork_nodes p
WHERE p.id = n.parent_id;

UPDATE cowork_nodes n
SET properties = pg_temp.cowork_rekey(n.properties, NULL, NULL) || pg_temp.cowork_builtins(n.schedule, n.todo)
WHERE n.parent_id IS NULL;

-- A place among the siblings, in the order the old tree listed them.
UPDATE cowork_nodes n SET position = r.pos
FROM (SELECT id, lpad(row_number() OVER (PARTITION BY org_grn, parent_id ORDER BY title COLLATE "C", id)::text, 6, '0') AS pos
      FROM cowork_nodes) AS r
WHERE r.id = n.id;

-- .trash held nothing now but itself.
DELETE FROM cowork_nodes WHERE reserved = 'trash';

DROP INDEX cowork_nodes_parent_idx;
DROP INDEX cowork_nodes_schedule_idx;
DROP INDEX cowork_nodes_todo_idx;

ALTER TABLE cowork_nodes
    DROP COLUMN path,
    DROP COLUMN parent,
    DROP COLUMN drawer,
    DROP COLUMN schedule,
    DROP COLUMN todo,
    DROP COLUMN trashed_from,
    ALTER COLUMN position SET NOT NULL;

UPDATE cowork_nodes SET kind = 'page' WHERE kind IN ('drawer', 'schedule', 'todo');

ALTER TABLE cowork_nodes
    ADD CONSTRAINT cowork_nodes_kind_check CHECK (kind IN ('page', 'canvas', 'file', 'chat_room')),
    ADD CONSTRAINT cowork_nodes_title_check CHECK (char_length(title) <= 100),
    ADD CONSTRAINT cowork_nodes_reserved_top_check CHECK (reserved IS NULL OR parent_id IS NULL);

-- Only the memory is reserved now.
ALTER TABLE cowork_nodes DROP CONSTRAINT cowork_nodes_reserved_check,
    ADD CONSTRAINT cowork_nodes_reserved_check CHECK (reserved IN ('memory'));

CREATE INDEX cowork_nodes_children_idx ON cowork_nodes (org_grn, parent_id, position, id);
CREATE INDEX cowork_nodes_trash_idx ON cowork_nodes (org_grn, trashed_at) WHERE trashed_at IS NOT NULL;
CREATE UNIQUE INDEX cowork_nodes_reserved_idx ON cowork_nodes (org_grn, reserved) WHERE reserved IS NOT NULL;

ALTER TABLE cowork_node_versions
    DROP COLUMN path,
    DROP COLUMN drawer,
    DROP COLUMN schedule,
    DROP COLUMN todo,
    ALTER COLUMN title SET NOT NULL,
    ADD CONSTRAINT cowork_node_versions_title_check CHECK (char_length(title) <= 100);

-- The other tables decision 7 seals. A plaintext column it empties may
-- hold nothing once sealed, and a wake needs an ID of its own, since
-- whom it wakes is sealed and leaves the key.
ALTER TABLE cowork_files
    ADD COLUMN data_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_live_states
    ADD COLUMN state_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_live_updates
    ADD COLUMN data_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_comments
    DROP CONSTRAINT cowork_comments_body_check,
    ADD CONSTRAINT cowork_comments_body_check CHECK (octet_length(body) <= 8192),
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_room_messages
    DROP CONSTRAINT cowork_room_messages_body_check,
    ADD CONSTRAINT cowork_room_messages_body_check CHECK (octet_length(body) <= 32768),
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_copies
    DROP CONSTRAINT cowork_copies_name_check,
    ADD CONSTRAINT cowork_copies_name_check CHECK (char_length(name) <= 100),
    ADD COLUMN name_sealed bytea,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0);

ALTER TABLE cowork_wakes
    DROP CONSTRAINT cowork_wakes_pkey,
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN who_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    ADD PRIMARY KEY (id);

CREATE UNIQUE INDEX cowork_wakes_who_idx ON cowork_wakes (node_id, who) WHERE who <> '';
CREATE INDEX cowork_wakes_node_idx ON cowork_wakes (node_id);

DROP FUNCTION pg_temp.cowork_builtins(jsonb, jsonb);
DROP FUNCTION pg_temp.cowork_rekey(jsonb, jsonb, uuid);
DROP FUNCTION pg_temp.cowork_sheet(jsonb, uuid);
