DELETE FROM bot_usage_notices WHERE kind = 'egress-limit';

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped'));

DROP INDEX bot_usage_notices_monthly;
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_pkey;
ALTER TABLE bot_usage_notices ADD PRIMARY KEY (org_grn, period, kind);

ALTER TABLE bot_usage_notices DROP COLUMN bot_id;
