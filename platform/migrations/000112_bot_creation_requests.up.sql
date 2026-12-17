-- An organization asks a person to create a bot for it (ADR-0257). The
-- request carries the SOUL the organization wants, and the person reads
-- it, then accepts or refuses. Accepting creates the bot as an agent
-- of the organization, in the same transaction, so a request is
-- `accepted` exactly when its bot exists.
--
-- The SOUL is fixed when the request is made, so what the person
-- accepts is what the organization wrote and what both sides read. The
-- row is kept whatever the answer: the organization's record of whom it
-- asked, and the bot's SOUL.
--
-- The person and the requester are not foreign keys. A bot made by
-- request belongs to the organization and stays when its creator
-- leaves, and so does the record of how it came to be. A request is
-- offered to the person only while they are a member, which the store
-- decides when they list or answer it, and it lapses when `expires_at`
-- passes, after which it neither counts toward the person's cap nor
-- can be answered.
CREATE TABLE bot_creation_requests (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    person_grn   text NOT NULL,
    requested_by text NOT NULL,
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    soul         text NOT NULL CHECK (char_length(soul) BETWEEN 1 AND 65536),
    state        text NOT NULL CHECK (state IN ('asked', 'accepted', 'refused', 'withdrawn')),
    -- The agent the acceptance created.
    bot_grn      text UNIQUE REFERENCES agents (grn) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    decided_at   timestamptz,
    expires_at   timestamptz NOT NULL DEFAULT now() + interval '30 days',
    CHECK ((state = 'asked') = (decided_at IS NULL))
);

CREATE INDEX bot_creation_requests_org_idx ON bot_creation_requests (org_grn, created_at);
CREATE INDEX bot_creation_requests_person_idx ON bot_creation_requests (person_grn, created_at);
