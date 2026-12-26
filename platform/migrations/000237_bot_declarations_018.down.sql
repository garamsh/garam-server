-- The earlier release reads template.class and Workspace spec.class,
-- and refuses resources and a service's scope, so each live declaration
-- is rewritten back the same way (ADR-0431 decision 1). A size given
-- since is lost.

SET LOCAL lock_timeout = '5s';

SELECT 1 FROM instances ORDER BY grn FOR NO KEY UPDATE;

ALTER TABLE bot_declarations DROP CONSTRAINT bot_declarations_release_018;

CREATE FUNCTION pg_temp.declaration_017(object jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
WITH bare AS (
    SELECT CASE WHEN jsonb_typeof(object #> '{spec,permissions,services}') = 'array'
        THEN jsonb_set(object, '{spec,permissions,services}', (
            SELECT COALESCE(jsonb_agg(s - 'scope' ORDER BY n), '[]'::jsonb)
            FROM jsonb_array_elements(object #> '{spec,permissions,services}') WITH ORDINALITY AS a (s, n)))
        ELSE object
    END AS o
)
SELECT CASE
    WHEN o ->> 'kind' = 'Workspace'
        THEN jsonb_set(o #- '{spec,resources}', '{spec,class}', COALESCE(o #> '{spec,class}', '"standard"'))
    WHEN o ->> 'kind' = 'Bot' AND jsonb_typeof(o #> '{spec,workspaces}') = 'array'
        THEN jsonb_set(o, '{spec,workspaces}', (
            SELECT COALESCE(jsonb_agg(CASE WHEN attached ? 'template'
                THEN jsonb_set(attached #- '{template,resources}', '{template,class}',
                    COALESCE(attached #> '{template,class}', '"standard"'))
                ELSE attached
            END ORDER BY n), '[]'::jsonb)
            FROM jsonb_array_elements(o #> '{spec,workspaces}') WITH ORDINALITY AS a (attached, n)))
    ELSE o
END
FROM bare
$$;

UPDATE bot_declaration_changes SET object = pg_temp.declaration_017(object)
WHERE object IS DISTINCT FROM pg_temp.declaration_017(object);

WITH changed AS (
    SELECT id, instance_grn, pg_temp.declaration_017(object) AS object,
        row_number() OVER (PARTITION BY instance_grn ORDER BY last_seq) AS n,
        count(*) OVER (PARTITION BY instance_grn) AS total
    FROM bot_declarations
    WHERE NOT tombstoned AND object IS DISTINCT FROM pg_temp.declaration_017(object)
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

DROP FUNCTION pg_temp.declaration_017(jsonb);
