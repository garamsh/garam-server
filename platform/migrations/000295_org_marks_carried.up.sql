-- How far the policy service was told of each organization (ADR-0473
-- decision 7).
--
-- What this does to stored rows: a mark that waits to be carried is
-- given since 1, as nobody knows how long it has, so the organization's
-- number is not told until it was carried. The api of before leaves
-- told as it is and settles marks as it did.
SET LOCAL lock_timeout = '5s';

-- told is the last number the policy service was told for the
-- organization: every mark up to it was carried, or refused for good.
ALTER TABLE org_fences ADD COLUMN told bigint NOT NULL DEFAULT 0 CHECK (told >= 0);
CREATE INDEX org_fences_untold_idx ON org_fences (org_grn) WHERE told < marks;

-- since is the number of the first mark of the thing that is not carried
-- yet, where number is that of the last. It says nothing once the row is
-- settled.
ALTER TABLE org_marks ADD COLUMN since bigint;
UPDATE org_marks SET since = 1 WHERE generation IS NOT NULL;
ALTER TABLE org_marks ADD CONSTRAINT org_marks_since_check CHECK (generation IS NULL OR since IS NOT NULL);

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
    INSERT INTO org_marks AS m (org_grn, entity_type, entity_id, number, generation, since)
    VALUES (p_org, p_type, p_id, v_number, v_generation, v_number)
    ON CONFLICT (org_grn, entity_type, entity_id)
    DO UPDATE SET number = EXCLUDED.number, generation = EXCLUDED.generation, settled_at = NULL,
        since = CASE WHEN m.generation IS NULL THEN EXCLUDED.since ELSE m.since END;
END
$$;
