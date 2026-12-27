-- The values a sign-out reaches the chat's origin with (ADR-0460
-- decision 6): the hash of each beside the hash of the token of a chat
-- session of the sign-in, for a minute. The session ends before the
-- value is spent, so no key to it is kept.
--
-- What this does to stored rows: nothing. The table is new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE chat_sign_outs (
    value_hash text NOT NULL,
    session_hash text NOT NULL,
    user_grn text NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (value_hash, session_hash)
);

CREATE INDEX chat_sign_outs_expires_at_idx ON chat_sign_outs (expires_at);
CREATE INDEX chat_sign_outs_session_hash_idx ON chat_sign_outs (session_hash);
