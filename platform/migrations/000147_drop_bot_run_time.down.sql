-- The tables come back empty and no instance is metered: the counts,
-- the limits and the run-time notices the up migration dropped are not
-- restored.

ALTER TABLE instances ADD COLUMN metered boolean NOT NULL DEFAULT false;

CREATE TABLE bot_usage (
    org_grn text    NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    period  date    NOT NULL,
    hours   integer NOT NULL,

    PRIMARY KEY (org_grn, period),
    CONSTRAINT bot_usage_period_month CHECK (period = date_trunc('month', period)::date),
    CONSTRAINT bot_usage_hours CHECK (hours >= 0)
);

CREATE TABLE bot_usage_limits (
    org_grn text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    hours   integer NOT NULL,

    CONSTRAINT bot_usage_limits_hours CHECK (hours > 0)
);

INSERT INTO bot_usage (org_grn, period, hours)
SELECT DISTINCT org_grn, period, 0 FROM bot_usage_notices;

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind IN ('egress-limit', 'concurrent-bot-cap', 'disk-full')) = (bot_id <> ''));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit', 'concurrent-bot-cap', 'disk-full'));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_org_grn_fkey;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_org_grn_period_fkey
    FOREIGN KEY (org_grn, period) REFERENCES bot_usage (org_grn, period) ON DELETE CASCADE;
CREATE UNIQUE INDEX bot_usage_notices_monthly ON bot_usage_notices (org_grn, period, kind)
    WHERE kind IN ('warning', 'limit', 'stopped');
