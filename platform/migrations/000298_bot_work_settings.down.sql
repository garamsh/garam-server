SET LOCAL lock_timeout = '5s';

DROP TRIGGER bot_work_settings_clear_declaration ON bot_declarations;
DROP FUNCTION bot_work_settings_clear_declaration();

CREATE OR REPLACE FUNCTION org_change_kept(tbl name, r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_strip_nulls(CASE tbl
        WHEN 'orgs' THEN jsonb_build_object(
            'documentsDefaultRole', r -> 'cowork_default_role',
            'errands', r -> 'errands',
            'ordersPerMonth', r -> 'orders_per_month',
            'ordersPerPersonPerDay', r -> 'orders_per_person_day',
            'botHoursPerMonth', r -> 'bot_hours_per_month')
        WHEN 'groups' THEN jsonb_build_object('contact', r -> 'contact_grn')
        WHEN 'products' THEN jsonb_build_object('published', r -> 'published')
        ELSE '{}'::jsonb
    END)
$$;

ALTER TABLE orgs
    DROP COLUMN bot_work_stopped,
    DROP COLUMN bot_work_changed_at,
    DROP COLUMN bot_work_changed_by;

DROP TABLE bot_work_settings;
