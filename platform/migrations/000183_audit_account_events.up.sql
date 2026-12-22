-- One row per change garam made to a person's own account (ADR-0378).
-- An account belongs to no organization, so these rows reference none.
-- The subject is a user's GRN held as text and not referenced, so a
-- deleted account's rows stay naming it, as a change event's do. No
-- column holds a password or anything derived from one.
CREATE TABLE audit_account_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    subject_grn text NOT NULL,
    change      text NOT NULL CHECK (change IN ('password_changed')),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX audit_account_events_subject_idx ON audit_account_events (subject_grn, recorded_at DESC, id DESC);
