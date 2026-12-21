-- The way down of the reshape applies only while no row is sealed; the
-- release that seals carries `garam-server cowork unseal` for an
-- operator who must go back (ADR-0356 decision 11).
--
-- A page with children or a sheet becomes a drawer, one without either
-- whose values name a to-do's, then a schedule's, built-in properties
-- becomes a to-do, then a schedule, and the rest stay pages, canvases,
-- files and chat rooms. A trashed page goes back under .trash, from the
-- page it was under. A title becomes a name the way ADR-0287 makes one,
-- a name a sibling holds taking the lowest " (n)" free. What the old
-- model had no place for is not written back: a property of the status
-- or people kind, a built-in value no schedule or to-do holds, a date's
-- end, the other views of a sheet and, for a drawer, the default type,
-- which is "page".
DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    FOREACH t IN ARRAY ARRAY['cowork_nodes', 'cowork_node_versions', 'cowork_files', 'cowork_live_states',
                             'cowork_live_updates', 'cowork_comments', 'cowork_room_messages',
                             'cowork_copies', 'cowork_wakes', 'cowork_runs'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION 'cowork rows of % are sealed; run garam-server cowork unseal before going back', t;
        END IF;
    END LOOP;
END
$$;

-- The name an old node makes of a title.
CREATE FUNCTION pg_temp.cowork_name(title text) RETURNS text
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT coalesce(nullif(btrim(left(regexp_replace(regexp_replace(replace(title, '/', '-'), '[\t\r\n]+', ' ', 'g'), '^[\s.]+', ''), 100)), ''), 'Untitled')
$$;

-- A page's values by the names of the fields of its parent's sheet.
CREATE FUNCTION pg_temp.cowork_unkey(props jsonb, sh jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT coalesce(jsonb_object_agg(x.k, x.v), '{}'::jsonb)
    FROM (
        SELECT CASE WHEN left(kv.key, 1) = '~' THEN substr(kv.key, 2) ELSE d.def ->> 'name' END AS k,
               CASE WHEN left(kv.key, 1) = '~' THEN kv.value
                    WHEN d.def ->> 'kind' = 'date' THEN kv.value -> 'start'
                    WHEN d.def ->> 'kind' = 'select' THEN to_jsonb(o.v)
                    ELSE kv.value END AS v
        FROM jsonb_each(props) AS kv
        LEFT JOIN LATERAL (
            SELECT dd.def FROM jsonb_array_elements(sh -> 'properties') AS dd (def)
            WHERE dd.def ->> 'id' = kv.key AND dd.def ->> 'kind' IN ('text', 'number', 'date', 'person', 'select', 'checkbox') LIMIT 1) AS d ON true
        LEFT JOIN LATERAL (
            SELECT oo.opt ->> 'name' AS v FROM jsonb_array_elements(d.def -> 'options') AS oo (opt)
            WHERE oo.opt ->> 'id' = kv.value #>> '{}' LIMIT 1) AS o ON true
        WHERE left(kv.key, 1) = '~' OR (d.def IS NOT NULL AND (d.def ->> 'kind' <> 'select' OR o.v IS NOT NULL))
    ) AS x
$$;

-- The drawer a sheet was, or an empty one.
CREATE FUNCTION pg_temp.cowork_drawer(sh jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT jsonb_build_object(
        'fields', coalesce((
            SELECT jsonb_agg(jsonb_build_object('name', d.def ->> 'name', 'kind', d.def ->> 'kind')
                             || CASE WHEN d.def ->> 'kind' = 'select' THEN jsonb_build_object('options', coalesce((
                                    SELECT jsonb_agg(o.opt -> 'name' ORDER BY o.ord)
                                    FROM jsonb_array_elements(d.def -> 'options') WITH ORDINALITY AS o (opt, ord)), '[]'::jsonb))
                                ELSE '{}'::jsonb END
                             ORDER BY d.ord)
            FROM jsonb_array_elements(sh -> 'properties') WITH ORDINALITY AS d (def, ord)
            WHERE d.def ->> 'kind' IN ('text', 'number', 'date', 'person', 'select', 'checkbox')), '[]'::jsonb),
        'defaultType', 'page',
        'template', coalesce(sh ->> 'template', ''),
        'view', CASE sh -> 'views' -> 0 ->> 'layout' WHEN 'board' THEN 'board' WHEN 'calendar' THEN 'calendar' ELSE
                    CASE WHEN sh IS NULL THEN 'list' ELSE 'table' END END)
$$;

-- What a schedule's and a to-do's built-in properties say, as their
-- columns held it.
CREATE FUNCTION pg_temp.cowork_schedule(props jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'start', props -> 'when' -> 'start', 'end', props -> 'when' -> 'end',
        'attendees', coalesce(props -> 'attendees', '[]'::jsonb), 'room', props -> 'room'))
$$;

CREATE FUNCTION pg_temp.cowork_todo(props jsonb, author text, runs jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'assignee', props -> 'assignee',
        'accountable', coalesce(props -> 'accountable', to_jsonb(author)),
        'status', CASE coalesce(props ->> 'status', 'planned') WHEN 'review' THEN 'waiting' ELSE coalesce(props ->> 'status', 'planned') END,
        'due', props -> 'due' -> 'start',
        'runs', runs))
$$;

-- The old columns, beside the new until the new are read.
ALTER TABLE cowork_nodes
    DROP CONSTRAINT cowork_nodes_kind_check,
    DROP CONSTRAINT cowork_nodes_reserved_check,
    ADD COLUMN path         text,
    ADD COLUMN parent       text,
    ADD COLUMN name         text,
    ADD COLUMN type         text,
    ADD COLUMN drawer       jsonb,
    ADD COLUMN schedule     jsonb,
    ADD COLUMN todo         jsonb,
    ADD COLUMN trashed_from text;

-- .trash, made for every organization that has a node.
INSERT INTO cowork_nodes (org_grn, kind, title, reserved, position, author_grn, editor_grn, size)
SELECT DISTINCT org_grn, 'page', '.trash', 'trash', '000000', 'garam', 'garam', 0 FROM cowork_nodes;

-- The old tree: a page trashed under a parent that is not trashed
-- stands under .trash, the rest where their parent is.
CREATE TEMP TABLE reshape_tree ON COMMIT DROP AS
SELECT n.id, n.org_grn, n.position,
       CASE WHEN n.reserved IS NULL AND n.trashed_at IS NOT NULL AND (p.id IS NULL OR p.trashed_at IS NULL)
            THEN (SELECT t.id FROM cowork_nodes t WHERE t.org_grn = n.org_grn AND t.reserved = 'trash')
            ELSE n.parent_id END AS vparent,
       CASE WHEN n.reserved IS NOT NULL THEN n.title ELSE pg_temp.cowork_name(n.title) END AS base,
       NULL::text AS name, NULL::text AS path
FROM cowork_nodes n LEFT JOIN cowork_nodes p ON p.id = n.parent_id;

UPDATE reshape_tree t SET name = CASE WHEN r.rn = 1 THEN t.base
        ELSE btrim(left(t.base, 100 - length(' (' || r.rn || ')'))) || ' (' || r.rn || ')' END
FROM (SELECT id, row_number() OVER (PARTITION BY org_grn, vparent, base ORDER BY position, id) AS rn FROM reshape_tree) AS r
WHERE r.id = t.id;

WITH RECURSIVE walk AS (
    SELECT id, name AS path FROM reshape_tree WHERE vparent IS NULL
    UNION ALL
    SELECT c.id, w.path || '/' || c.name FROM reshape_tree c JOIN walk w ON c.vparent = w.id
)
UPDATE reshape_tree t SET path = w.path FROM walk w WHERE w.id = t.id;

UPDATE cowork_nodes n
SET path = t.path, name = t.name,
    parent = coalesce((SELECT v.path FROM reshape_tree v WHERE v.id = t.vparent), '')
FROM reshape_tree t WHERE t.id = n.id;

UPDATE cowork_nodes n
SET trashed_from = coalesce((SELECT v.path FROM reshape_tree v WHERE v.id = n.parent_id), '')
FROM reshape_tree t
WHERE t.id = n.id AND n.parent = '.trash';

-- The type a page was.
UPDATE cowork_nodes n
SET type = CASE
        WHEN n.reserved IS NOT NULL OR n.sheet IS NOT NULL OR EXISTS (SELECT 1 FROM cowork_nodes c WHERE c.parent_id = n.id) THEN 'drawer'
        WHEN n.kind <> 'page' THEN n.kind
        WHEN n.properties ?| ARRAY['status', 'assignee', 'accountable', 'due'] THEN 'todo'
        WHEN n.properties ? 'when' THEN 'schedule'
        ELSE 'page' END;

UPDATE cowork_nodes n
SET drawer = pg_temp.cowork_drawer(CASE WHEN n.reserved IS NULL THEN n.sheet END)
WHERE n.type = 'drawer';

UPDATE cowork_nodes n
SET schedule = pg_temp.cowork_schedule(n.properties)
WHERE n.type = 'schedule';

UPDATE cowork_nodes n
SET todo = pg_temp.cowork_todo(n.properties, n.author_grn, coalesce((
        SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('bot', r.bot, 'at', r.at, 'outcome', r.outcome,
                                                              'note', nullif(r.note, ''))) ORDER BY r.seq)
        FROM cowork_runs r WHERE r.node_id = n.id), '[]'::jsonb))
WHERE n.type = 'todo';

-- Values by the names of the parent's fields, which for a node of the
-- top or under a node that is no drawer there are none.
UPDATE cowork_nodes n SET properties = pg_temp.cowork_unkey(n.properties, p.sheet)
FROM cowork_nodes p WHERE p.id = n.parent_id;

UPDATE cowork_nodes n SET properties = '{}'::jsonb WHERE n.parent_id IS NULL;

-- Versions as the old model kept them.
ALTER TABLE cowork_node_versions
    ADD COLUMN path     text,
    ADD COLUMN drawer   jsonb,
    ADD COLUMN schedule jsonb,
    ADD COLUMN todo     jsonb;

UPDATE cowork_node_versions v
SET path = coalesce((SELECT p.path || '/' FROM cowork_nodes n JOIN cowork_nodes p ON p.id = v.parent_id WHERE n.id = v.node_id), '')
           || pg_temp.cowork_name(v.title),
    drawer = CASE WHEN n.type = 'drawer' THEN pg_temp.cowork_drawer(v.sheet) END,
    schedule = CASE WHEN n.type = 'schedule' THEN pg_temp.cowork_schedule(v.properties) END,
    todo = CASE WHEN n.type = 'todo' THEN pg_temp.cowork_todo(v.properties, n.author_grn, coalesce((
        SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('bot', r.bot, 'at', r.at, 'outcome', r.outcome,
                                                              'note', nullif(r.note, ''))) ORDER BY r.seq)
        FROM cowork_runs r WHERE r.node_id = v.node_id AND r.at <= v.at), '[]'::jsonb)) END
FROM cowork_nodes n WHERE n.id = v.node_id;

UPDATE cowork_node_versions v
SET properties = pg_temp.cowork_unkey(v.properties, p.sheet)
FROM cowork_nodes p WHERE p.id = v.parent_id;

UPDATE cowork_node_versions SET properties = '{}'::jsonb WHERE parent_id IS NULL;

-- The old constraints and indexes.
DROP INDEX cowork_nodes_children_idx;
DROP INDEX cowork_nodes_trash_idx;
DROP INDEX cowork_nodes_reserved_idx;

ALTER TABLE cowork_nodes
    DROP CONSTRAINT cowork_nodes_title_check,
    DROP CONSTRAINT cowork_nodes_reserved_top_check,
    DROP COLUMN parent_id,
    DROP COLUMN title,
    DROP COLUMN kind,
    DROP COLUMN position,
    DROP COLUMN sheet,
    DROP COLUMN trashed_at,
    DROP COLUMN links,
    DROP COLUMN title_sealed,
    DROP COLUMN body_sealed,
    DROP COLUMN properties_sealed,
    DROP COLUMN sheet_sealed,
    DROP COLUMN links_sealed,
    DROP COLUMN key_version,
    ALTER COLUMN path SET NOT NULL,
    ALTER COLUMN parent SET NOT NULL,
    ALTER COLUMN name SET NOT NULL,
    ALTER COLUMN type SET NOT NULL,
    ADD CONSTRAINT cowork_nodes_path_check CHECK (char_length(path) BETWEEN 1 AND 1000),
    ADD CONSTRAINT cowork_nodes_name_check CHECK (char_length(name) BETWEEN 1 AND 100),
    ADD CONSTRAINT cowork_nodes_type_check CHECK (type IN ('drawer', 'page', 'chat_room', 'schedule', 'todo', 'file', 'canvas')),
    ADD CONSTRAINT cowork_nodes_reserved_check CHECK (reserved IN ('trash', 'memory')),
    ADD UNIQUE (org_grn, path),
    ADD CHECK ((type = 'drawer') = (drawer IS NOT NULL)),
    ADD CHECK (reserved IS NULL OR (type = 'drawer' AND parent = '')),
    ADD CONSTRAINT cowork_nodes_schedule_check CHECK ((type = 'schedule') = (schedule IS NOT NULL)),
    ADD CONSTRAINT cowork_nodes_todo_check CHECK ((type = 'todo') = (todo IS NOT NULL));

ALTER TABLE cowork_node_versions
    DROP CONSTRAINT cowork_node_versions_title_check,
    DROP COLUMN title,
    DROP COLUMN parent_id,
    DROP COLUMN sheet,
    DROP COLUMN title_sealed,
    DROP COLUMN body_sealed,
    DROP COLUMN properties_sealed,
    DROP COLUMN sheet_sealed,
    DROP COLUMN key_version,
    ALTER COLUMN path SET NOT NULL;

ALTER TABLE cowork_nodes
    ADD COLUMN search tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, name || ' ' || body)) STORED;

CREATE INDEX cowork_nodes_parent_idx ON cowork_nodes (org_grn, parent, name);
CREATE INDEX cowork_nodes_search_idx ON cowork_nodes USING gin (search);
CREATE INDEX cowork_nodes_schedule_idx ON cowork_nodes (org_grn) WHERE type = 'schedule';
CREATE INDEX cowork_nodes_todo_idx ON cowork_nodes (org_grn) WHERE type = 'todo';

CREATE FUNCTION cowork_node_links(body text) RETURNS text[]
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    SELECT coalesce(array_agg(DISTINCT m[1]), '{}'::text[])
    FROM regexp_matches(body, '\]\(node:([0-9a-f-]{36})\)', 'g') AS m
$$;

CREATE INDEX cowork_nodes_links_idx ON cowork_nodes USING gin (cowork_node_links(body));

-- The tables decision 7 seals.
DROP INDEX cowork_wakes_who_idx;
DROP INDEX cowork_wakes_node_idx;
ALTER TABLE cowork_wakes
    DROP CONSTRAINT cowork_wakes_pkey,
    DROP COLUMN id,
    DROP COLUMN who_sealed,
    DROP COLUMN key_version,
    ADD PRIMARY KEY (node_id, who);

ALTER TABLE cowork_copies
    DROP CONSTRAINT cowork_copies_name_check,
    ADD CONSTRAINT cowork_copies_name_check CHECK (char_length(name) BETWEEN 1 AND 100),
    DROP COLUMN name_sealed,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version;

ALTER TABLE cowork_room_messages
    DROP CONSTRAINT cowork_room_messages_body_check,
    ADD CONSTRAINT cowork_room_messages_body_check CHECK (octet_length(body) BETWEEN 1 AND 32768),
    DROP COLUMN body_sealed,
    DROP COLUMN key_version;

ALTER TABLE cowork_comments
    DROP CONSTRAINT cowork_comments_body_check,
    ADD CONSTRAINT cowork_comments_body_check CHECK (octet_length(body) BETWEEN 1 AND 8192),
    DROP COLUMN body_sealed,
    DROP COLUMN key_version;

ALTER TABLE cowork_live_updates DROP COLUMN data_sealed, DROP COLUMN key_version;
ALTER TABLE cowork_live_states DROP COLUMN state_sealed, DROP COLUMN key_version;
ALTER TABLE cowork_files DROP COLUMN data_sealed, DROP COLUMN key_version;

DROP TABLE cowork_runs;

DROP FUNCTION pg_temp.cowork_todo(jsonb, text, jsonb);
DROP FUNCTION pg_temp.cowork_schedule(jsonb);
DROP FUNCTION pg_temp.cowork_drawer(jsonb);
DROP FUNCTION pg_temp.cowork_unkey(jsonb, jsonb);
DROP FUNCTION pg_temp.cowork_name(text);
