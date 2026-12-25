-- The webhooks of a person's automations (garam ADR-0428). One is its
-- bot's record's: deleting the record or the person deletes it and
-- every request it holds. id is 128 random bits, which an address names
-- it by.
--
-- The secret, and what came in a request, are sealed under the owner's
-- space key and are never in plaintext.
CREATE TABLE webhooks (
    id            uuid PRIMARY KEY,
    bot_grn       text NOT NULL REFERENCES personal_bots (grn) ON DELETE CASCADE,
    automation    text NOT NULL CHECK (automation ~ '^[A-Z2-7]{26}$'),
    secret_sealed bytea NOT NULL,
    key_version   integer NOT NULL CHECK (key_version > 0),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (bot_grn, automation)
);

-- A row outlives its body, NULL once the PC has it or after seven days:
-- its signature says that the request came.
CREATE TABLE webhook_requests (
    id           uuid PRIMARY KEY,
    webhook_id   uuid NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    signature    bytea NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now(),
    event_sealed bytea,
    body_sealed  bytea,
    key_version  integer NOT NULL CHECK (key_version > 0),
    cut          boolean NOT NULL,
    UNIQUE (webhook_id, signature)
);
CREATE INDEX webhook_requests_received ON webhook_requests (webhook_id, received_at);
CREATE INDEX webhook_requests_waiting ON webhook_requests (webhook_id, received_at) WHERE body_sealed IS NOT NULL;
CREATE INDEX webhook_requests_held ON webhook_requests (received_at) WHERE body_sealed IS NOT NULL;
