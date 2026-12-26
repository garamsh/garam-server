-- Interface 1 release 0.18.0 has no template.class, no Workspace
-- spec.class, no spec.pool, no WorkspaceClass and no BotPool, so the
-- declarations garam holds are rewritten once (ADR-0431 decision 1).

SET LOCAL lock_timeout = '5s';

-- A write holds the record's instances row first (000085), so every
-- record's row is taken before a declaration is read.
SELECT 1 FROM instances ORDER BY grn FOR NO KEY UPDATE;

-- What cannot be rewritten without choosing for its owner stops the
-- migration: a live declaration of a removed kind, and a service that
-- names no scope.
DO $$
DECLARE
    named text;
BEGIN
    SELECT string_agg(format('%s (%s %s/%s on %s)', id, kind, namespace, name, instance_grn), ', '
        ORDER BY instance_grn, id)
    INTO named
    FROM bot_declarations
    WHERE NOT tombstoned
      AND (kind IN ('WorkspaceClass', 'BotPool')
        OR jsonb_path_exists(object, '$.spec.permissions.services[*] ? (!exists(@.scope))'));
    IF named IS NOT NULL THEN
        RAISE EXCEPTION 'interface 1 release 0.18.0 admits no declaration of a removed kind and no service without a scope; remove these first: %', named;
    END IF;
END
$$;

CREATE FUNCTION pg_temp.declaration_018(object jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
SELECT CASE
    WHEN object ->> 'kind' = 'Workspace' THEN object #- '{spec,class}'
    WHEN object ->> 'kind' = 'Bot' AND jsonb_typeof(object #> '{spec,workspaces}') = 'array'
        THEN jsonb_set(object #- '{spec,pool}', '{spec,workspaces}', (
            SELECT COALESCE(jsonb_agg(attached #- '{template,class}' ORDER BY n), '[]'::jsonb)
            FROM jsonb_array_elements(object #> '{spec,workspaces}') WITH ORDINALITY AS a (attached, n)))
    WHEN object ->> 'kind' = 'Bot' THEN object #- '{spec,pool}'
    ELSE object
END
$$;

-- A connector behind in a record's log reads none of the removed form
-- either.
DELETE FROM bot_declaration_changes WHERE object ->> 'kind' IN ('WorkspaceClass', 'BotPool');
UPDATE bot_declaration_changes SET object = pg_temp.declaration_018(object)
WHERE object IS DISTINCT FROM pg_temp.declaration_018(object);

-- A report is refused for a removed kind from here on, so the ones kept
-- lose their objects of one.
UPDATE bot_reports SET report = jsonb_set(report, '{objects}', (
    SELECT COALESCE(jsonb_agg(o ORDER BY n), '[]'::jsonb)
    FROM jsonb_array_elements(report -> 'objects') WITH ORDINALITY AS a (o, n)
    WHERE o ->> 'kind' NOT IN ('WorkspaceClass', 'BotPool')))
WHERE jsonb_path_exists(report, '$.objects[*] ? (@.kind == "WorkspaceClass" || @.kind == "BotPool")');

-- Each live declaration that changes takes its next generation and the
-- record's next position, and its apply is appended to the log.
WITH changed AS (
    SELECT id, instance_grn, pg_temp.declaration_018(object) AS object,
        row_number() OVER (PARTITION BY instance_grn ORDER BY last_seq) AS n,
        count(*) OVER (PARTITION BY instance_grn) AS total
    FROM bot_declarations
    WHERE NOT tombstoned AND object IS DISTINCT FROM pg_temp.declaration_018(object)
), heads AS (
    INSERT INTO bot_declaration_heads (instance_grn, head)
    SELECT instance_grn, count(*) FROM changed GROUP BY instance_grn
    ON CONFLICT (instance_grn) DO UPDATE SET head = bot_declaration_heads.head + EXCLUDED.head
    RETURNING instance_grn, head
), written AS (
    UPDATE bot_declarations d
    SET object = c.object, generation = d.generation + 1, last_seq = h.head - c.total + c.n,
        updated_at = now(), traceparent = NULL
    FROM changed c JOIN heads h ON h.instance_grn = c.instance_grn
    WHERE d.id = c.id
    RETURNING d.id, d.instance_grn, d.generation, d.object, d.last_seq, d.updated_at
), logged AS (
    INSERT INTO bot_declaration_changes (instance_grn, seq, op, declaration_id, generation, object, written_at)
    SELECT instance_grn, last_seq, 'apply', id, generation, object, updated_at FROM written
    RETURNING instance_grn
)
SELECT pg_notify('garam_bot_declarations', instance_grn) FROM (SELECT DISTINCT instance_grn FROM logged) r;

DROP FUNCTION pg_temp.declaration_018(jsonb);

-- A server of the earlier release still running beside this one is
-- refused the old form rather than storing what nothing reads.
ALTER TABLE bot_declarations ADD CONSTRAINT bot_declarations_release_018 CHECK (
    tombstoned OR (
        kind NOT IN ('WorkspaceClass', 'BotPool')
        AND NOT jsonb_path_exists(object, '$.spec.pool')
        AND NOT jsonb_path_exists(object, '$.spec.class')
        AND NOT jsonb_path_exists(object, '$.spec.workspaces[*].template.class')));
