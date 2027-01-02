-- What garam writes in Slack for an organization, its own lines and the bots'
-- answers, goes one at a time of each sort (ADR-0478 decision 10): one
-- replica has the turn until it is done or the time it was left is over.
--
-- What this does to stored rows: nothing.

CREATE TABLE slack_turns (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    sort    text NOT NULL CHECK (sort IN ('lines', 'answers')),
    -- Who has it, made anew each time it is taken.
    holder  uuid NOT NULL,
    until   timestamptz NOT NULL,
    PRIMARY KEY (org_grn, sort)
);
