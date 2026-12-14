-- A stop of a bot's workspace for its egress is told to the organization
-- once for each stop, beside the run-time notices that are told once a
-- month (garam#2902). bot_id names the bot whose workspace was stopped
-- for an `egress-limit` notice, and is empty for the others. The
-- run-time kinds stay one a kind a month, by a unique index of their own.

ALTER TABLE bot_usage_notices ADD COLUMN bot_id text NOT NULL DEFAULT '';

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_pkey;
ALTER TABLE bot_usage_notices ADD PRIMARY KEY (org_grn, period, kind, bot_id, noticed_at);
CREATE UNIQUE INDEX bot_usage_notices_monthly ON bot_usage_notices (org_grn, period, kind)
    WHERE kind IN ('warning', 'limit', 'stopped');

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit'));
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind = 'egress-limit') = (bot_id <> ''));
