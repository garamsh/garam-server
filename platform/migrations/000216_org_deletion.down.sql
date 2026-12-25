DROP TABLE installation_endings;
DROP TRIGGER bot_declarations_not_while_deleted ON bot_declarations;
DROP TRIGGER installations_not_while_deleted ON installations;
DROP TRIGGER org_members_not_while_deleted ON org_members;
DROP FUNCTION refuse_declaring_for_a_deleted_org();
DROP FUNCTION refuse_installing_of_a_deleted_org();
DROP FUNCTION refuse_joining_a_deleted_org();
DROP FUNCTION refuse_while_org_is_deleted(text);
DROP TABLE org_deletions;
DROP TRIGGER orgs_keep_orders ON orgs;
DROP FUNCTION keep_orders_of_deleted_org();
DROP FUNCTION order_is_makers_own(text, text, text);
-- An order went with its maker before.
DELETE FROM store_orders WHERE maker_org_grn IS NULL;
ALTER TABLE store_orders
    DROP CONSTRAINT store_orders_maker,
    DROP COLUMN deleted_maker,
    ALTER COLUMN maker_org_grn SET NOT NULL;
