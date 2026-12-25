SET LOCAL lock_timeout = '5s';

-- An order without a maker has no place in the schema before, and it is
-- its orderer's: going back stops rather than delete it.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM store_orders WHERE maker_org_grn IS NULL) THEN
        RAISE EXCEPTION 'orders of deleted organizations are kept for who placed them; 000216 cannot be undone';
    END IF;
END;
$$;

DROP INDEX cowork_errands_org_idx;
DROP INDEX cowork_errand_events_org_idx;
DROP INDEX messages_sender_org_idx;
DROP INDEX messages_recipient_org_idx;
DROP TRIGGER orgs_leave_nothing ON orgs;
DROP FUNCTION forget_deleted_org();
DROP VIEW running_declarations;
DROP TABLE installation_endings;
DROP TRIGGER connections_not_while_deleted ON connections;
DROP TRIGGER bot_declarations_not_while_deleted ON bot_declarations;
DROP TRIGGER installations_not_while_deleted ON installations;
DROP TRIGGER org_members_not_while_deleted ON org_members;
DROP FUNCTION refuse_declaring_for_a_deleted_org();
DROP FUNCTION refuse_installing_of_a_deleted_org();
DROP FUNCTION refuse_joining_a_deleted_org();
DROP FUNCTION refuse_while_org_is_deleted(text);
DROP TRIGGER orgs_begun ON orgs;
DROP FUNCTION refuse_deletion_not_begun();
DROP TABLE org_deletions;
DROP TRIGGER orgs_keep_orders ON orgs;
DROP FUNCTION keep_orders_of_deleted_org();
DROP FUNCTION order_is_makers_own(text, text, text);
ALTER TABLE store_orders
    DROP CONSTRAINT store_orders_maker,
    DROP COLUMN deleted_maker,
    ALTER COLUMN maker_org_grn SET NOT NULL;
