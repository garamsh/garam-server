-- The structure 000112, 000140 and 000109 gave requests, a member's
-- approval and invitations, without the rows the up removed: those do
-- not come back. Every registration reads as its owner's, run on their
-- PC.
CREATE TABLE bot_creation_requests (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    person_grn   text NOT NULL,
    requested_by text NOT NULL,
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    soul         text NOT NULL CHECK (char_length(soul) BETWEEN 1 AND 65536),
    state        text NOT NULL CHECK (state IN ('asked', 'accepted', 'refused', 'withdrawn')),
    bot_grn      text UNIQUE REFERENCES bots (grn) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    decided_at   timestamptz,
    expires_at   timestamptz NOT NULL DEFAULT now() + interval '30 days',
    CHECK ((state = 'asked') = (decided_at IS NULL))
);

CREATE INDEX bot_creation_requests_org_idx ON bot_creation_requests (org_grn, created_at);
CREATE INDEX bot_creation_requests_person_idx ON bot_creation_requests (person_grn, created_at);

ALTER TABLE bot_enrollments
    ADD COLUMN bot_request_id uuid
        CONSTRAINT bot_enrollments_bot_request_id_fkey REFERENCES bot_creation_requests (id) ON DELETE CASCADE;

CREATE INDEX bot_enrollments_bot_request_idx
    ON bot_enrollments (bot_request_id) WHERE bot_request_id IS NOT NULL;

ALTER TABLE registered_bots
    DROP CONSTRAINT registered_bots_offer_check,
    DROP CONSTRAINT registered_bots_state_check,
    ADD COLUMN started_by text NOT NULL DEFAULT 'owner' CHECK (started_by IN ('owner', 'organization')),
    ADD COLUMN runs_on text CHECK (runs_on IN ('member_pc', 'cluster')),
    ADD CONSTRAINT registered_bots_state_check CHECK (state IN ('requested', 'invited', 'active', 'ended'));

UPDATE registered_bots SET runs_on = 'member_pc' WHERE state <> 'ended' OR soul IS NOT NULL;

ALTER TABLE registered_bots
    ALTER COLUMN started_by DROP DEFAULT,
    ADD CONSTRAINT registered_bots_check CHECK (state IN ('invited', 'ended')
        OR (runs_on IS NOT NULL AND isolation IS NOT NULL AND soul IS NOT NULL AND soul_version IS NOT NULL));
