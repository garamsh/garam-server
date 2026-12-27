-- How far the bots on an organization's clusters reach (ADR-0431
-- decision 3): the open internet, or the hosts listed beside it.
SET LOCAL lock_timeout = '5s';

ALTER TABLE orgs
    ADD COLUMN bot_internet text NOT NULL DEFAULT 'open'
        CONSTRAINT orgs_bot_internet CHECK (bot_internet IN ('open', 'listed')),
    ADD COLUMN bot_hosts text[] NOT NULL DEFAULT '{}';

-- One row for each change of the two, naming who made it. The
-- organization is referenced, so its deletion takes the rows, as it
-- takes its other change events (ADR-0201).
CREATE TABLE audit_bot_reach_changes (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    actor_grn    text NOT NULL,
    bot_internet text NOT NULL,
    bot_hosts    text[] NOT NULL,
    recorded_at  timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX audit_bot_reach_changes_org_idx ON audit_bot_reach_changes (org_grn, recorded_at DESC, id DESC);
