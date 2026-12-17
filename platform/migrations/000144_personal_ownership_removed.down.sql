-- The structure a person's own installations and instances had
-- (000108, 000113), without the rows the up removed: those do not come
-- back.
ALTER TABLE installations
    ALTER COLUMN org_grn DROP NOT NULL,
    ADD COLUMN user_grn text REFERENCES users (grn) ON DELETE CASCADE,
    DROP CONSTRAINT installations_grn_ownership,
    ADD CONSTRAINT installations_one_owner CHECK ((org_grn IS NULL) <> (user_grn IS NULL)),
    ADD CONSTRAINT installations_grn_ownership
        CHECK (grn_service(grn) = 'iam' AND grn_type(grn) = 'installation'
           AND grn_org(grn) = COALESCE(grn_id(org_grn), 'user-' || grn_id(user_grn))
           AND grn_id(grn) = grn_id(app_grn)),
    ADD CONSTRAINT installations_user_app_unique UNIQUE (user_grn, app_grn);

ALTER TABLE instances
    ALTER COLUMN org_grn DROP NOT NULL,
    ADD COLUMN user_grn text REFERENCES users (grn) ON DELETE CASCADE,
    DROP CONSTRAINT instances_grn_ownership,
    ADD CONSTRAINT instances_one_owner CHECK ((org_grn IS NULL) <> (user_grn IS NULL)),
    ADD CONSTRAINT instances_grn_ownership
        CHECK (grn_service(grn) = 'iam' AND grn_type(grn) = 'instance'
           AND grn_org(grn) = COALESCE(grn_id(org_grn), 'user-' || grn_id(user_grn))
           AND grn_org(grn) <> ''
           AND grn_org(installation_grn) = grn_org(grn));

CREATE INDEX instances_user_idx ON instances (user_grn) WHERE user_grn IS NOT NULL;
-- A person's installation holds one instance, as the default cluster's app does.
CREATE UNIQUE INDEX instances_user_installation_unique ON instances (installation_grn) WHERE user_grn IS NOT NULL;

-- The policy service holds an organization's entities. A person's own
-- installation and instance are decided by garam and are no
-- organization's, so they raise no mark.
DROP TRIGGER policy_outbox_installations ON installations;
DROP TRIGGER policy_outbox_instances ON instances;
DROP TRIGGER policy_outbox_installations_revoked ON installations;

CREATE TRIGGER policy_outbox_installations_insert
    AFTER INSERT ON installations
    FOR EACH ROW WHEN (NEW.org_grn IS NOT NULL) EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_installations_delete
    AFTER DELETE ON installations
    FOR EACH ROW WHEN (OLD.org_grn IS NOT NULL) EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_installations_revoked
    AFTER UPDATE OF revoked_at ON installations
    FOR EACH ROW WHEN (NEW.org_grn IS NOT NULL) EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_instances_insert
    AFTER INSERT ON instances
    FOR EACH ROW WHEN (NEW.org_grn IS NOT NULL) EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_instances_delete
    AFTER DELETE ON instances
    FOR EACH ROW WHEN (OLD.org_grn IS NOT NULL) EXECUTE FUNCTION policy_outbox_track();

-- A person's bot is no entity of the policy service either: the segment
-- `user-` opens no organization's identifier, which is sixteen hex digits.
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
    IF v_row.kind = 'Bot' AND v_row.instance_grn NOT LIKE 'grn:user-%' THEN
        PERFORM policy_outbox_mark('Iam::Bot',
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id);
    END IF;
    RETURN NULL;
END
$$;

DROP INDEX instances_user_installation_unique;
CREATE UNIQUE INDEX instances_user_installation_unique ON instances (installation_grn)
    WHERE user_grn IS NOT NULL AND installation_grn LIKE '%/iam/installation/garam-default-cluster';
