DROP TRIGGER policy_outbox_installations_insert ON installations;
DROP TRIGGER policy_outbox_installations_delete ON installations;
DROP TRIGGER policy_outbox_installations_revoked ON installations;
DROP TRIGGER policy_outbox_instances_insert ON instances;
DROP TRIGGER policy_outbox_instances_delete ON instances;

DELETE FROM instances WHERE user_grn IS NOT NULL;
DELETE FROM installations WHERE user_grn IS NOT NULL;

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
