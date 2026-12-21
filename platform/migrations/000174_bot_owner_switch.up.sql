-- A person's own bots, outside any organization (ADR-0362 decision 1,
-- ADR-0368): `grn:root/iam/bot/<id>`, the identifier drawn by garam and
-- never given to another bot. The owner is a column, not part of the
-- GRN, and deleting the person deletes their bots. switched_off_at is
-- the bot's switch (decision 9): set, every exchange for it is refused.
CREATE TABLE personal_bots (
    grn             text PRIMARY KEY CHECK (grn LIKE 'grn:root/iam/bot/%'),
    owner_grn       text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    name            text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128),
    created_at      timestamptz NOT NULL DEFAULT now(),
    switched_off_at timestamptz
);
CREATE INDEX personal_bots_owner ON personal_bots (owner_grn, created_at);

-- The switch of an organization's bot, declared on a cluster or a
-- personal bot registered with it: a row is a bot switched off, by its
-- GRN, whatever its kind. Deleting the organization deletes its rows.
CREATE TABLE bot_switch_offs (
    bot_grn         text PRIMARY KEY CHECK (bot_grn LIKE 'grn:%/iam/bot/%'),
    org_grn         text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    switched_off_at timestamptz NOT NULL DEFAULT now()
);
