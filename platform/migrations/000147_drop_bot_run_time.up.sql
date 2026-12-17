-- garam counts no bot run time and keeps no limit on it, and no plan caps
-- an organization's concurrent bots (root ADR-0326, garam#2997). What
-- stays is a stop of a bot's workspace, for its egress or a full disk,
-- told to the organization of the bot's instance on any instance. The
-- month's count, the organization's own limit and the metered flag go,
-- with the notices of the run time and of the plan's cap.

DELETE FROM bot_usage_notices WHERE kind NOT IN ('egress-limit', 'disk-full');

DROP INDEX bot_usage_notices_monthly;
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_org_grn_period_fkey;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_org_grn_fkey
    FOREIGN KEY (org_grn) REFERENCES orgs (grn) ON DELETE CASCADE;
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('egress-limit', 'disk-full'));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot CHECK (bot_id <> '');

DROP TABLE bot_usage_limits;
DROP TABLE bot_usage;
ALTER TABLE instances DROP COLUMN metered;
