-- An agent is a bot (ADR-0203): every stored `Iam::Agent`, `iam/agent`
-- GRN and `agent` action name reads as its `bot` one, so what was
-- written of an agent decides of the bot it now is. A forbid naming an
-- agent action forbids the bot action, which no manifest would do for
-- a name it no longer declares. `agent.read` becomes `bot.read`, which
-- it already was in meaning (ADR-0197).
--
-- It runs as one transaction, and a rewritten row matches none of the
-- patterns, so a run after a failed one starts over and a second run
-- changes nothing. There is no down file: the agent names are declared
-- by no manifest any more, so nothing written in them would decide.

-- A source text's agent names, as Cedar admits them: whitespace may
-- sit around `::`, and the supervisor's attribute is read as `.agent`
-- or tested with `has agent`.
CREATE OR REPLACE FUNCTION pg_temp.bot_source(source text) RETURNS text AS $$
    SELECT regexp_replace(regexp_replace(regexp_replace(regexp_replace(
           regexp_replace(regexp_replace(source,
        '(Iam\s*::\s*)Agent\M', '\1Bot', 'g'),
        '(Iam\s*::\s*Action\s*::\s*")agent(-template)?\.', '\1bot\2.', 'g'),
        'iam:agent(-template)?\.', 'iam:bot\1.', 'g'),
        '/iam/agent/', '/iam/bot/', 'g'),
        '\mhas(\s+)agent\M', 'has\1bot', 'g'),
        '\.(\s*)agent\M', '.\1bot', 'g')
$$ LANGUAGE sql IMMUTABLE;

-- A GRN, a wire-form action name or a system policy id.
CREATE OR REPLACE FUNCTION pg_temp.bot_name(name text) RETURNS text AS $$
    SELECT regexp_replace(regexp_replace(regexp_replace(regexp_replace(name,
        '/iam/agent/', '/iam/bot/', 'g'),
        '^iam:agent(-template)?\.', 'iam:bot\1.'),
        '^(operator|supervisor)-agent-', '\1-bot-'),
        '^agent-message-send$', 'bot-message-send')
$$ LANGUAGE sql IMMUTABLE;

-- A JSON value's agent types and GRNs: an entity's uid, parents and
-- attributes, and a role link's principal and resource. A string value
-- is quoted in the text form, so a type matches whole.
CREATE OR REPLACE FUNCTION pg_temp.bot_json(value jsonb) RETURNS jsonb AS $$
    SELECT replace(replace(value::text,
        '"Iam::Agent"', '"Iam::Bot"'),
        '/iam/agent/', '/iam/bot/')::jsonb
$$ LANGUAGE sql IMMUTABLE;

-- A declared bot and a renamed agent of one organization holding one
-- identifier would become one entity. The platform refuses its own
-- migration first (ADR-0203); this refuses the store's, rather than
-- merging the two.
DO $$
DECLARE
    taken text;
BEGIN
    SELECT a.entity_id INTO taken
    FROM entities a
    JOIN entities b
      ON b.entity_type = 'Iam::Bot'
     AND b.entity_id = replace(a.entity_id, '/iam/agent/', '/iam/bot/')
    WHERE a.entity_type = 'Iam::Agent'
    LIMIT 1;
    IF taken IS NOT NULL THEN
        RAISE EXCEPTION 'agent % and a bot hold one identifier', taken;
    END IF;
END;
$$;

-- An entity's key is referenced with no cascade on update, so a renamed
-- agent is written under its new key, its references moved to it, and
-- the old row deleted. Its sequence goes with it, so a change the
-- platform sent before the rename and delivers late is still refused.
INSERT INTO entities (entity_type, entity_id, sequence, document)
SELECT 'Iam::Bot', pg_temp.bot_name(entity_id), sequence, pg_temp.bot_json(document)
FROM entities
WHERE entity_type = 'Iam::Agent';

UPDATE entity_references
SET entity_type = 'Iam::Bot', entity_id = pg_temp.bot_name(entity_id)
WHERE entity_type = 'Iam::Agent';

DELETE FROM entities WHERE entity_type = 'Iam::Agent';

UPDATE entity_references
SET target_type = 'Iam::Bot', target_id = pg_temp.bot_name(target_id)
WHERE target_type = 'Iam::Agent';

-- A supervisor's held bot is its `bot` attribute, and an operator's
-- operations name the bot actions, `agent.read`'s two names becoming
-- one. Every other document names an agent only by type and GRN.
UPDATE entities
SET document = jsonb_set(document #- '{attrs,agent}', '{attrs,bot}', document #> '{attrs,agent}')
WHERE entity_type = 'Iam::Supervisor' AND document #> '{attrs,agent}' IS NOT NULL;

UPDATE entities
SET document = jsonb_set(document, '{attrs,operations}', (
    SELECT jsonb_agg(DISTINCT pg_temp.bot_name(operation))
    FROM jsonb_array_elements_text(document #> '{attrs,operations}') AS operation
))
WHERE entity_type = 'Iam::Operator'
  AND EXISTS (
    SELECT 1 FROM jsonb_array_elements_text(document #> '{attrs,operations}') AS operation
    WHERE operation LIKE 'iam:agent%'
  );

UPDATE entities
SET document = pg_temp.bot_json(document)
WHERE document::text LIKE '%"Iam::Agent"%' OR document::text LIKE '%/iam/agent/%';

-- A version is never rewritten (ADR-0002) but by this: the trigger
-- that refuses it is lifted for these rows alone and is back before
-- the transaction ends.
ALTER TABLE policy_versions DISABLE TRIGGER policy_versions_append_only;

UPDATE policy_versions
SET body = CASE
        WHEN body ? 'source'
        THEN jsonb_set(pg_temp.bot_json(body - 'source'), '{source}',
                       to_jsonb(pg_temp.bot_source(body->>'source')))
        ELSE pg_temp.bot_json(body)
    END,
    created_by = pg_temp.bot_name(created_by)
WHERE body::text <> pg_temp.bot_json(body)::text
   OR (body ? 'source' AND body->>'source' <> pg_temp.bot_source(body->>'source'))
   OR created_by <> pg_temp.bot_name(created_by);

ALTER TABLE policy_versions ENABLE TRIGGER policy_versions_append_only;

-- What the record shows of a write or a denial is named as it now is.
-- A denial's identity is left as it was taken, so one recorded before
-- and one after are counted apart within the hour they share.
UPDATE audit_records
SET subject = pg_temp.bot_name(subject),
    action = pg_temp.bot_name(action),
    resource = pg_temp.bot_name(resource),
    policy_ids = ARRAY(SELECT pg_temp.bot_name(id) FROM unnest(policy_ids) AS id)
WHERE subject LIKE '%/iam/agent/%'
   OR action LIKE 'iam:agent%'
   OR resource LIKE '%/iam/agent/%'
   OR EXISTS (SELECT 1 FROM unnest(policy_ids) AS id WHERE id <> pg_temp.bot_name(id));

DROP FUNCTION pg_temp.bot_source(text);
DROP FUNCTION pg_temp.bot_name(text);
DROP FUNCTION pg_temp.bot_json(jsonb);
