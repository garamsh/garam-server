-- What this does to stored rows: how far the policy service was told is
-- forgotten. It is told again once the migration runs again.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION policy_outbox_mark(p_type text, p_id text, p_org text) RETURNS void
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_number     bigint;
    v_generation bigint;
BEGIN
    INSERT INTO org_fences AS f (org_grn, marks) VALUES (p_org, 1)
    ON CONFLICT (org_grn) DO UPDATE SET marks = f.marks + 1
    RETURNING marks INTO v_number;
    PERFORM policy_outbox_mark(p_type, p_id);
    SELECT generation INTO STRICT v_generation FROM policy_outbox
    WHERE entity_type = p_type AND entity_id = p_id;
    INSERT INTO org_marks (org_grn, entity_type, entity_id, number, generation)
    VALUES (p_org, p_type, p_id, v_number, v_generation)
    ON CONFLICT (org_grn, entity_type, entity_id)
    DO UPDATE SET number = EXCLUDED.number, generation = EXCLUDED.generation, settled_at = NULL;
END
$$;
ALTER TABLE org_marks DROP COLUMN since;
ALTER TABLE org_fences DROP COLUMN told;
