SET LOCAL lock_timeout = '5s';

DROP TRIGGER policies_org_deleted ON entities;
DROP FUNCTION policies_forget_org();
