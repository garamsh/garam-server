-- What an organization's bots use of the default bot cluster, counted in
-- bot-hours a calendar month (ADR-0237). instances.metered marks an
-- instance of the cluster garam runs for organizations; only a token
-- exchanged for a bot placed on a metered instance is counted. The
-- organization's limit is the deployment's configured default unless
-- bot_usage_limits holds one for it.

ALTER TABLE instances ADD COLUMN metered boolean NOT NULL DEFAULT false;

CREATE TABLE bot_usage (
    org_grn text    NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- The first day of the month, UTC.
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

-- The organization's notices, one a kind a month, kept so that it is
-- told once and the front end can read that it was.
CREATE TABLE bot_usage_notices (
    org_grn     text        NOT NULL,
    period      date        NOT NULL,
    kind        text        NOT NULL,
    noticed_at  timestamptz NOT NULL,

    PRIMARY KEY (org_grn, period, kind),
    FOREIGN KEY (org_grn, period) REFERENCES bot_usage (org_grn, period) ON DELETE CASCADE,
    CONSTRAINT bot_usage_notices_kind CHECK (kind IN ('warning', 'limit', 'stopped'))
);
