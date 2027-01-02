-- A line of the platform's tables is undone by the operation that does
-- the reverse (ADR-0473 decision 10), and the row that operation writes
-- is tied to the one it undid in the same transaction.

SET LOCAL lock_timeout = '5s';

CREATE INDEX org_changes_item_idx ON org_changes (org_grn, item, id);

-- What of a thing a line changed, by which two lines are said to have
-- changed the same.
CREATE FUNCTION org_change_touched(operation text, event text, before jsonb, after jsonb) RETURNS text[]
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE
        -- Who left and came back is another membership, with none of
        -- what the one before held.
        WHEN event IN ('member_added', 'member_removed') THEN ARRAY['role', 'suspension']
        -- By event too: a deletion of an account suspends, and takes it back.
        WHEN event IN ('member_suspended', 'member_resumed')
            OR operation IN ('suspendOrgMember', 'resumeOrgMember') THEN ARRAY['suspension']
        WHEN operation IN ('addGroupMember', 'removeGroupMember',
            'addProjectMember', 'removeProjectMember') THEN ARRAY['membership']
        WHEN operation IN ('switchOffBot', 'switchOnBot') THEN ARRAY['switch']
        WHEN operation IN ('createInvitation', 'revokeInvitation') THEN ARRAY['invitation']
        WHEN operation IN ('putGroupGrant', 'deleteGroupGrant') THEN ARRAY['grant']
        ELSE ARRAY(SELECT jsonb_object_keys(coalesce(before, '{}') || coalesce(after, '{}')) EXCEPT SELECT 'place')
    END
$$;

-- The newest row that changed, after the row p_id, what that one did, 0
-- where none did. p_except is a row that is not counted.
CREATE FUNCTION org_change_changed_by(p_id bigint, p_except bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT coalesce(max(later.id), 0) FROM (
        SELECT l.id FROM org_changes c JOIN org_changes l
            ON l.org_grn = c.org_grn AND l.item = c.item AND l.id > c.id
        WHERE c.id = p_id
            AND l.member_grn IS NOT DISTINCT FROM c.member_grn
            -- A team holds a role at each of several places.
            AND coalesce(l.after ->> 'place', l.before ->> 'place', c.after ->> 'place', c.before ->> 'place', '')
                = coalesce(c.after ->> 'place', c.before ->> 'place', l.after ->> 'place', l.before ->> 'place', '')
            AND org_change_touched(l.operation, l.event, l.before, l.after)
                && org_change_touched(c.operation, c.event, c.before, c.after)
        UNION ALL
        -- Who was put into a team or a project, or taken out of it, has
        -- since left the organization.
        SELECT l.id FROM org_changes c JOIN org_changes l
            ON l.org_grn = c.org_grn AND l.item = c.member_grn AND l.id > c.id
        WHERE c.id = p_id AND l.event = 'member_removed'
            AND org_change_touched(c.operation, c.event, c.before, c.after) = ARRAY['membership']
    ) later WHERE later.id IS DISTINCT FROM p_except
$$;

-- Ties the row a request wrote to the one it was to undo. A request
-- that finds the thing otherwise than that row left it writes nothing.
CREATE FUNCTION org_change_undoing() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    undoes bigint := (org_change_setting() ->> 'undoes')::bigint;
    n org_changes;
    t org_changes;
BEGIN
    IF undoes IS NULL THEN
        RETURN NULL;
    END IF;
    -- Read at the commit: a request's writes of one thing are one row.
    SELECT * INTO n FROM org_changes WHERE id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    -- Held to the commit, so that of two presses one waits and reads
    -- what the other did.
    SELECT * INTO t FROM org_changes WHERE id = undoes AND org_grn = n.org_grn FOR UPDATE;
    -- A request writes rows of other things too.
    IF NOT FOUND OR t.item IS DISTINCT FROM n.item OR t.member_grn IS DISTINCT FROM n.member_grn
        OR NOT org_change_touched(t.operation, t.event, t.before, t.after)
            && org_change_touched(n.operation, n.event, n.before, n.after) THEN
        RETURN NULL;
    END IF;
    IF t.undone_by IS NOT NULL AND t.undone_by <> n.id
        OR org_change_changed_by(t.id, n.id) <> 0
        -- What the request found is what the line left.
        OR EXISTS (
            SELECT 1 FROM jsonb_each(coalesce(n.before, '{}')) b
            JOIN jsonb_each(coalesce(t.after, '{}')) a USING (key)
            WHERE a.value <> b.value
                -- A suspension does not hold the role beside it.
                AND NOT (key = 'role' AND t.operation IN ('suspendOrgMember', 'resumeOrgMember'))) THEN
        RAISE EXCEPTION 'org_changes: % was changed since', undoes USING ERRCODE = 'GA001';
    END IF;
    UPDATE org_changes SET undone_by = n.id WHERE id = t.id;
    RETURN NULL;
END
$$;

CREATE CONSTRAINT TRIGGER org_change_undoing AFTER INSERT ON org_changes
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_change_undoing();
