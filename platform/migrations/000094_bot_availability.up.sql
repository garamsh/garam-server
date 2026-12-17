-- A bot's availability as garam last judged it (ADR-0197): the status
-- and reason its place's report and garam's clock give, since when,
-- and the version a watcher's cursor names. A row is written where a
-- judgement differs in status or reason, and its version is drawn at
-- that write, so a version only grows for one bot.

CREATE SEQUENCE bot_availability_version_seq;

CREATE TABLE bot_availability (
    bot_id              text PRIMARY KEY REFERENCES bot_declarations (id) ON DELETE CASCADE,
    status              text NOT NULL,
    reason              text NOT NULL,
    observed_generation bigint,
    since               timestamptz NOT NULL,
    version             bigint NOT NULL DEFAULT nextval('bot_availability_version_seq'),
    -- What the place reported for the bot, kept as display data.
    reported            jsonb,

    CONSTRAINT bot_availability_status CHECK (status IN ('True', 'False', 'Unknown')),
    CONSTRAINT bot_availability_reason CHECK (reason <> '')
);
