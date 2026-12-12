-- Presence and work items of an organization's participants (ADR-0278).
-- A participant is a member, an agent or an active registered bot of the
-- organization, kept as a GRN the store checked when it was written, not
-- a foreign key, as the chat does (ADR-0274): a member who leaves leaves
-- their work items readable and their presence unlisted.
--
-- A participant's presence is what they last reported and when. Whether
-- it still holds is read against the clock, so a participant who stops
-- reporting is offline without anyone writing that down.
CREATE TABLE org_presence (
    org_grn         text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    participant_grn text NOT NULL,
    status          text NOT NULL CHECK (status IN ('online', 'away', 'offline')),
    seen_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, participant_grn)
);

-- What a participant has been given to do: a title, where it lives, and
-- whether the participant is at it or waiting on something.
CREATE TABLE org_work_items (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn       text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    assignee_grn  text NOT NULL,
    given_by_grn  text NOT NULL,
    title         text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    context       text NOT NULL DEFAULT '' CHECK (char_length(context) <= 200),
    state         text NOT NULL CHECK (state IN ('working', 'waiting', 'done')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX org_work_items_assignee_idx ON org_work_items (org_grn, assignee_grn, updated_at DESC);
