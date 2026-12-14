-- An organization's documents and folders move into its Cowork
-- (ADR-0300), and the tables of ADR-0277 go. A folder becomes a drawer
-- at the top, a document a page in its folder's drawer, or at the top,
-- and a canvas document a canvas node. Each keeps its id, its author,
-- its last editor, its times and its versions, so what linked it still
-- finds it and its history reads as it was.
--
-- A node's name is its title made a name (ADR-0287): a "/" becomes a
-- "-", a line break or a tab a space, leading dots go, and it is cut to
-- 100 characters. A name the drawer already holds takes the lowest
-- " (n)" free, as a node made in Cowork does. A page's description, which
-- a node has no place for, opens its body as a paragraph where the body
-- still fits; a canvas's is dropped. A document only its author and the
-- administrators could change is changed by every member who writes in
-- Cowork from now on.
DO $$
DECLARE
    empty_drawer constant jsonb := '{"fields": [], "defaultType": "page", "template": "", "view": "list"}';
    f       record;
    d       record;
    v_base   text;
    v_name   text;
    v_parent text;
    v_body   text;
    v_n      integer;
BEGIN
    CREATE TEMP TABLE moved_folders (id uuid PRIMARY KEY, path text NOT NULL) ON COMMIT DROP;

    -- The trash and the bots' memory, which Cowork makes with an
    -- organization's first node.
    INSERT INTO cowork_nodes (org_grn, path, parent, name, type, reserved, drawer, author_grn, editor_grn, size)
    SELECT o.org_grn, r.path, '', r.path, 'drawer', r.reserved, empty_drawer, 'garam', 'garam', octet_length(empty_drawer::text)
    FROM (SELECT org_grn FROM org_document_folders UNION SELECT org_grn FROM org_documents) AS o,
         (VALUES ('.trash', 'trash'), ('.memory', 'memory')) AS r (path, reserved)
    ON CONFLICT (org_grn, path) DO NOTHING;

    FOR f IN SELECT * FROM org_document_folders ORDER BY org_grn, created_at, id LOOP
        v_base := regexp_replace(regexp_replace(replace(f.name, '/', '-'), '[\t\r\n]+', ' ', 'g'), '^[\s.]+', '');
        v_base := btrim(left(v_base, 100));
        IF v_base = '' THEN
            v_base := 'Folder';
        END IF;
        v_n := 1;
        v_name := v_base;
        WHILE EXISTS (SELECT 1 FROM cowork_nodes WHERE org_grn = f.org_grn AND path = v_name) LOOP
            v_n := v_n + 1;
            v_name := btrim(left(v_base, 100 - length(' (' || v_n || ')'))) || ' (' || v_n || ')';
        END LOOP;
        INSERT INTO cowork_nodes (id, org_grn, path, parent, name, type, drawer, author_grn, editor_grn, size,
                                  created_at, changed_at)
        VALUES (f.id, f.org_grn, v_name, '', v_name, 'drawer', empty_drawer, f.created_by, f.created_by, 0,
                f.created_at, f.created_at);
        INSERT INTO moved_folders (id, path) VALUES (f.id, v_name);
    END LOOP;

    FOR d IN SELECT * FROM org_documents ORDER BY org_grn, created_at, id LOOP
        v_parent := coalesce((SELECT path FROM moved_folders WHERE id = d.folder_id), '');
        v_base := regexp_replace(regexp_replace(replace(d.title, '/', '-'), '[\t\r\n]+', ' ', 'g'), '^[\s.]+', '');
        v_base := btrim(left(v_base, 100));
        IF v_base = '' THEN
            v_base := 'Document';
        END IF;
        v_n := 1;
        v_name := v_base;
        WHILE EXISTS (SELECT 1 FROM cowork_nodes
                      WHERE org_grn = d.org_grn AND path = CASE WHEN v_parent = '' THEN v_name ELSE v_parent || '/' || v_name END) LOOP
            v_n := v_n + 1;
            v_name := btrim(left(v_base, 100 - length(' (' || v_n || ')'))) || ' (' || v_n || ')';
        END LOOP;
        v_body := d.content;
        IF d.format <> 'canvas' AND d.description <> ''
           AND octet_length(d.description) + 2 + octet_length(d.content) <= 131072 THEN
            v_body := d.description || E'\n\n' || d.content;
        END IF;
        INSERT INTO cowork_nodes (id, org_grn, path, parent, name, type, body, author_grn, editor_grn, version, size,
                                  created_at, changed_at)
        VALUES (d.id, d.org_grn, CASE WHEN v_parent = '' THEN v_name ELSE v_parent || '/' || v_name END, v_parent, v_name,
                CASE WHEN d.format = 'canvas' THEN 'canvas' ELSE 'page' END, v_body, d.author_grn, d.editor_grn,
                d.version, 0, d.created_at, d.changed_at);
        -- Every version as it was, at the place it stands now; the
        -- latest is the body as it now reads.
        INSERT INTO cowork_node_versions (node_id, version, kind, path, body, properties, editor_grn, size, at)
        SELECT v.document_id, v.version, v.kind, nn.path,
               CASE WHEN v.version = d.version THEN v_body ELSE v.content END,
               '{}', v.editor_grn, 0, v.at
        FROM org_document_versions v
        JOIN cowork_nodes nn ON nn.id = v.document_id
        WHERE v.document_id = d.id;
    END LOOP;

    -- A folder's drawer has one version, the one that made it.
    INSERT INTO cowork_node_versions (node_id, version, kind, path, body, properties, drawer, editor_grn, size, at)
    SELECT n.id, 1, 'create', n.path, '', '{}', n.drawer, n.author_grn, 0, n.created_at
    FROM cowork_nodes n JOIN moved_folders m ON m.id = n.id;

    -- Sizes as Cowork counts them: what the row keeps.
    UPDATE cowork_nodes
    SET size = octet_length(body) + octet_length(properties::text) + coalesce(octet_length(drawer::text), 0)
    WHERE id IN (SELECT id FROM org_documents UNION SELECT id FROM moved_folders);
    UPDATE cowork_node_versions
    SET size = octet_length(body) + octet_length(properties::text) + coalesce(octet_length(drawer::text), 0)
    WHERE node_id IN (SELECT id FROM org_documents UNION SELECT id FROM moved_folders);
END
$$;

DROP TABLE org_document_versions;
DROP TABLE org_documents;
DROP TABLE org_document_folders;
