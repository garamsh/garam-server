-- What an organization's clusters' bots start by themselves, and what
-- turns it off (garam ADR-0481 decisions 12 and 15; ADR-0475
-- decision 11).
--
-- What this adds:
--   bot_work_settings: one row a bot somebody switched. No row is on.
--   orgs.bot_work_stopped and who changed it: the organization's
-- switch.
--   A trigger that deletes a bot's row as its declaration goes.
--
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_work_settings (
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn     text PRIMARY KEY,
    switched_on boolean NOT NULL,
    changed_by  text,
    changed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bot_work_settings_of_org ON bot_work_settings (org_grn);

ALTER TABLE orgs
    ADD COLUMN bot_work_stopped boolean NOT NULL DEFAULT false,
    ADD COLUMN bot_work_changed_at timestamptz,
    ADD COLUMN bot_work_changed_by text;

-- As migration 000289 made it, with the organization's switch.
CREATE OR REPLACE FUNCTION org_change_kept(tbl name, r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_strip_nulls(CASE tbl
        WHEN 'orgs' THEN jsonb_build_object(
            'documentsDefaultRole', r -> 'cowork_default_role',
            'errands', r -> 'errands',
            'ordersPerMonth', r -> 'orders_per_month',
            'ordersPerPersonPerDay', r -> 'orders_per_person_day',
            'botHoursPerMonth', r -> 'bot_hours_per_month',
            'botWorkStopped', r -> 'bot_work_stopped')
        WHEN 'groups' THEN jsonb_build_object('contact', r -> 'contact_grn')
        WHEN 'products' THEN jsonb_build_object('published', r -> 'published')
        ELSE '{}'::jsonb
    END)
$$;

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_work_settings
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('bot_grn');

-- A switch goes with the declaration of its bot, as bot_switch_offs do.
CREATE FUNCTION bot_work_settings_clear_declaration() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM bot_work_settings
        WHERE bot_grn = 'grn:' || grn_org(v_row.instance_grn) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_work_settings_clear_declaration
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_work_settings_clear_declaration();
