ALTER INDEX sessions_signed_in_from_idx RENAME TO sessions_handed_off_from_idx;
ALTER TABLE sessions RENAME CONSTRAINT sessions_signed_in_from_is_browser TO sessions_handed_off_is_browser;
ALTER TABLE sessions RENAME CONSTRAINT sessions_signed_in_from_fkey TO sessions_handed_off_from_fkey;
ALTER TABLE sessions RENAME COLUMN signed_in_from TO handed_off_from;

CREATE TABLE session_handoffs (
    code_hash  text PRIMARY KEY,
    state_hash text NOT NULL,
    session_id uuid NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE INDEX session_handoffs_expires_at_idx ON session_handoffs (expires_at);
CREATE INDEX session_handoffs_session_id_idx ON session_handoffs (session_id);
