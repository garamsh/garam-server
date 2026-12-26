SET LOCAL lock_timeout = '5s';

DROP TRIGGER audit_trials_org_deleted ON entities;
DROP FUNCTION audit_trials_forget_org();
DROP TABLE audit_trials;
