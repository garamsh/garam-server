SET LOCAL lock_timeout = '5s';

-- An organization's policies, its role links and guardrails with every
-- version of them, leave with it (ADR-0422), when the entity's owner
-- writes its tombstone, as its audit records do.
CREATE FUNCTION policies_forget_org() RETURNS trigger AS $$
BEGIN
    DELETE FROM policies WHERE org_grn = NEW.entity_id;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER policies_org_deleted
    AFTER INSERT OR UPDATE ON entities
    FOR EACH ROW
    WHEN (NEW.entity_type = 'Iam::Org' AND NEW.document IS NULL)
    EXECUTE FUNCTION policies_forget_org();

DELETE FROM policies p USING entities e
WHERE e.entity_type = 'Iam::Org' AND e.entity_id = p.org_grn AND e.document IS NULL;
