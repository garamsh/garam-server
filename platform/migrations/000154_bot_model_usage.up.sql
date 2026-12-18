-- The egress gateway's LLM usage and limit events a cluster's connector
-- reported for an org bot (garam#3103, cluster-connection REP-14), one
-- row an event, kept once by the reporting instance, its source and its
-- id. bot_id is the Bot declaration's identifier, placed on the instance;
-- period is the month of the event's time, UTC. A usage event carries
-- the counts and no limit; a limit event the limit and no counts. route
-- and model are the gateway's names, display data.
CREATE TABLE bot_model_usage (
    instance_grn  text        NOT NULL REFERENCES instances (grn) ON DELETE CASCADE,
    source        text        NOT NULL,
    event_id      text        NOT NULL,
    org_grn       text        NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_id        text        NOT NULL,
    period        date        NOT NULL,
    at            timestamptz NOT NULL,
    route         text        NOT NULL,
    model         text        NOT NULL,
    requests      bigint      NOT NULL DEFAULT 0,
    input_tokens  bigint      NOT NULL DEFAULT 0,
    output_tokens bigint      NOT NULL DEFAULT 0,
    refused       bigint      NOT NULL DEFAULT 0,
    limit_kind    text,
    retry_after   timestamptz,
    received_at   timestamptz NOT NULL,

    PRIMARY KEY (instance_grn, source, event_id),
    CONSTRAINT bot_model_usage_period_month CHECK (period = date_trunc('month', period)::date),
    CONSTRAINT bot_model_usage_counts CHECK (requests >= 0 AND input_tokens >= 0 AND output_tokens >= 0 AND refused >= 0),
    CONSTRAINT bot_model_usage_limit CHECK (limit_kind IS NULL OR limit_kind IN ('requestsPerMinute', 'tokensPerDay'))
);

CREATE INDEX bot_model_usage_org_period ON bot_model_usage (org_grn, period, bot_id);
CREATE INDEX bot_model_usage_org_limits ON bot_model_usage (org_grn, at) WHERE limit_kind IS NOT NULL;
