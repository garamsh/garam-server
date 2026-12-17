-- A personal bot runs only on its owner's PC, and garam's servers and
-- clusters hold an organization's things alone (ADR-0323): no person
-- owns an installation or an instance, neither of the default cluster
-- (ADR-0250, ADR-0252) nor of a cluster they registered (ADR-0254).
-- This is lossy: a person's installations and instances go, and with
-- them, by their foreign keys, the instances' keys, tokens and
-- declarations. Before it is applied where the rows are real, count them:
--   SELECT count(*) FROM installations WHERE user_grn IS NOT NULL;
--   SELECT count(*) FROM instances WHERE user_grn IS NOT NULL;
--   SELECT count(*) FROM bot_declarations WHERE instance_grn LIKE 'grn:user-%';
-- The rows go while the triggers of 000108 still pass over a person's
-- rows, so the policy service is marked for none of them.
DELETE FROM instances WHERE user_grn IS NOT NULL;
DELETE FROM installations WHERE user_grn IS NOT NULL;

DROP TRIGGER policy_outbox_installations_insert ON installations;
DROP TRIGGER policy_outbox_installations_delete ON installations;
DROP TRIGGER policy_outbox_installations_revoked ON installations;
DROP TRIGGER policy_outbox_instances_insert ON instances;
DROP TRIGGER policy_outbox_instances_delete ON instances;

CREATE TRIGGER policy_outbox_installations
    AFTER INSERT OR DELETE ON installations
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_installations_revoked
    AFTER UPDATE OF revoked_at ON installations
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_instances
    AFTER INSERT OR DELETE ON instances
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();

DROP INDEX instances_user_installation_unique;
DROP INDEX instances_user_idx;
ALTER TABLE instances
    DROP CONSTRAINT instances_grn_ownership,
    DROP CONSTRAINT instances_one_owner,
    DROP COLUMN user_grn,
    ALTER COLUMN org_grn SET NOT NULL,
    ADD CONSTRAINT instances_grn_ownership
        CHECK (grn_service(grn) = 'iam' AND grn_type(grn) = 'instance'
           AND grn_org(grn) = grn_id(org_grn) AND grn_org(grn) <> ''
           AND grn_org(installation_grn) = grn_org(grn));
ALTER TABLE installations
    DROP CONSTRAINT installations_user_app_unique,
    DROP CONSTRAINT installations_grn_ownership,
    DROP CONSTRAINT installations_one_owner,
    DROP COLUMN user_grn,
    ALTER COLUMN org_grn SET NOT NULL,
    ADD CONSTRAINT installations_grn_ownership
        CHECK (grn_service(grn) = 'iam' AND grn_type(grn) = 'installation'
           AND grn_org(grn) = grn_id(org_grn) AND grn_id(grn) = grn_id(app_grn));

-- Every bot is an organization's again, so every one is an entity of
-- the policy service.
CREATE OR REPLACE FUNCTION policy_outbox_track_bot() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' THEN
        PERFORM policy_outbox_mark('Iam::Bot',
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id);
    END IF;
    RETURN NULL;
END
$$;
