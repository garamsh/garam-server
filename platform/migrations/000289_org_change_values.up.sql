-- A line of the access log says what a change needs to be done backwards
-- (ADR-0473 decision 10): identifiers, labels, switches and numbers, and
-- no text a person wrote.

-- What else of a row an update of it keeps, under the names the API has
-- for the settings. A line that makes or removes the row has none.
CREATE FUNCTION org_change_kept(tbl name, r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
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

-- As migration 000256 made it, with what org_change_kept adds to an
-- update and the place of a team's role.
CREATE OR REPLACE FUNCTION org_change_of_row() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    s jsonb := org_change_setting();
    was jsonb;
    now_is jsonb;
    r jsonb;
    org text;
    thing text;
    part text;
    row_key text;
    is_set boolean := coalesce(TG_ARGV[2] = 'set', false);
    before_values jsonb;
    after_values jsonb;
    was_values jsonb;
    now_values jsonb;
BEGIN
    IF s IS NULL OR NOT coalesce(s -> 'tables' ? TG_TABLE_NAME, false) THEN
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        was := to_jsonb(OLD) - '{updated_at,bot_internet,bot_hosts}'::text[];
    END IF;
    IF TG_OP <> 'DELETE' THEN
        now_is := to_jsonb(NEW) - '{updated_at,bot_internet,bot_hosts}'::text[];
    END IF;
    IF was = now_is THEN
        RETURN NULL;
    END IF;
    r := coalesce(now_is, was);
    org := coalesce(r ->> 'org_grn', s ->> 'org');
    IF org IS NULL OR NOT EXISTS (SELECT 1 FROM orgs WHERE grn = org) THEN
        RETURN NULL;
    END IF;
    thing := coalesce(s ->> 'item', r ->> TG_ARGV[0]);
    SELECT string_agg(r ->> name, ' ' ORDER BY ord) INTO part
    FROM unnest(string_to_array(TG_ARGV[1], ',')) WITH ORDINALITY AS u(name, ord);
    row_key := concat_ws(' ', TG_TABLE_NAME, coalesce(r ->> 'id', r ->> 'grn', r ->> TG_ARGV[0]), part);
    before_values := org_change_values(was);
    after_values := org_change_values(now_is);
    IF TG_OP = 'UPDATE' THEN
        was_values := before_values || org_change_kept(TG_TABLE_NAME, was);
        now_values := after_values || org_change_kept(TG_TABLE_NAME, now_is);
        SELECT coalesce(jsonb_object_agg(key, value), '{}') INTO before_values
        FROM jsonb_each(was_values)
        WHERE value IS DISTINCT FROM now_values -> key;
        SELECT coalesce(jsonb_object_agg(key, value), '{}') INTO after_values
        FROM jsonb_each(now_values)
        WHERE value IS DISTINCT FROM was_values -> key;
        -- A team holds a role at each of several places: a new role
        -- says at which.
        IF TG_TABLE_NAME = 'group_grants' AND (before_values <> '{}' OR after_values <> '{}') THEN
            before_values := before_values || jsonb_build_object('place', was -> 'resource_grn');
            after_values := after_values || jsonb_build_object('place', now_is -> 'resource_grn');
        END IF;
        IF is_set AND before_values = '{}' AND after_values = '{}' THEN
            RETURN NULL;
        END IF;
    ELSIF is_set THEN
        -- A row with no value of its own says that it was there.
        IF TG_OP = 'INSERT' AND after_values = '{}' THEN
            after_values := '{"state": "present"}';
        ELSIF TG_OP = 'DELETE' AND before_values = '{}' THEN
            before_values := '{"state": "present"}';
        END IF;
    END IF;

    IF TG_OP = 'DELETE' THEN
        -- What the request made and took away again did not happen.
        DELETE FROM org_changes c WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind'
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part AND c.made = row_key;
        IF FOUND THEN
            RETURN NULL;
        END IF;
        -- What it changed and then took away is left as it was first,
        -- with nothing after.
        UPDATE org_changes c SET after = NULL,
            before = nullif(before_values || coalesce(c.before, '{}'), '{}')
        WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind' AND c.event IS NULL
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part;
        IF FOUND THEN
            RETURN NULL;
        END IF;
    END IF;

    INSERT INTO org_changes AS c (org_grn, kind, item, item_name, member_grn, before, after, made)
    VALUES (org, s ->> 'kind', thing, r ->> 'name', part,
        nullif(before_values, '{}'), nullif(after_values, '{}'),
        CASE WHEN TG_OP = 'INSERT' THEN row_key END)
    ON CONFLICT (request_id, kind, item, member_grn) WHERE request_id IS NOT NULL AND event IS NULL
    DO UPDATE SET
        item_name = coalesce(excluded.item_name, c.item_name),
        before = nullif(coalesce(excluded.before, '{}') || coalesce(c.before, '{}'), '{}'),
        after = nullif(coalesce(c.after, '{}') || coalesce(excluded.after, '{}'), '{}'),
        made = CASE WHEN excluded.made IS NULL OR c.made = excluded.made THEN c.made END;
    IF is_set THEN
        DELETE FROM org_changes c WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind'
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part AND c.before = c.after;
    END IF;
    RETURN NULL;
END
$$;
