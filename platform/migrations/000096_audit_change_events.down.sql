DROP TRIGGER IF EXISTS audit_member_changed ON org_members;
DROP FUNCTION IF EXISTS audit_member_changed();
DROP TRIGGER IF EXISTS audit_org_created ON orgs;
DROP FUNCTION IF EXISTS audit_org_created();
DROP TABLE IF EXISTS audit_change_events;
