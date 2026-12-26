-- How a registered bot is drawn, as its owner's PC says it: the names of
-- the parts, as personal_bots holds them. Null is a bot no PC told of.
ALTER TABLE registered_bots ADD COLUMN look jsonb CHECK (jsonb_typeof(look) = 'object');

-- A person's menu of an organization goes with their membership of it,
-- however that ends (ADR-0429).
CREATE FUNCTION cowork_menu_of_member_clear() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE users SET preferences = preferences #- ARRAY['cowork', OLD.org_grn]
    WHERE grn = OLD.user_grn AND preferences->'cowork' ? OLD.org_grn;
    RETURN NULL;
END
$$;
CREATE TRIGGER cowork_menu_of_member AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION cowork_menu_of_member_clear();

-- The menus kept for organizations already left.
UPDATE users u SET preferences = jsonb_set(u.preferences, '{cowork}', coalesce((
    SELECT jsonb_object_agg(o.key, o.value) FROM jsonb_each(u.preferences->'cowork') o
    WHERE EXISTS (SELECT 1 FROM org_members m WHERE m.user_grn = u.grn AND m.org_grn = o.key)
), '{}'::jsonb))
WHERE u.preferences ? 'cowork';

-- Every request of a person reads their row whole, so the menus of all
-- their organizations are bounded together. NOT VALID: a row already
-- over is refused at its next write, and no upgrade fails on it.
ALTER TABLE users ADD CONSTRAINT users_cowork_menus_size
    CHECK (octet_length(preferences->>'cowork') <= 262144) NOT VALID;
