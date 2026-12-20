-- One row per password sign-up that presented no invitation, kept for
-- the sign-up window (ADR-0353). Nothing gates such a sign-up, so each
-- one is recorded before its verifier is derived or its user written,
-- and the statement that writes refuses past two counts: the live rows
-- of the whole deployment, and those of the one client address the
-- request came from. The table is the sign-ups' own, so filling it
-- sheds sign-ups and never a password sign-in.
--
-- client is the address the api resolved the request to, through the
-- proxies it trusts; attempt_id is an opaque identifier the handler
-- generates, not a secret anyone presents.
CREATE TABLE sign_up_attempts (
    attempt_id text PRIMARY KEY,
    client     text NOT NULL,
    expires_at timestamptz NOT NULL
);

-- Recording deletes what lapsed, and counts a client's live rows.
CREATE INDEX sign_up_attempts_expires_at_idx ON sign_up_attempts (expires_at);
CREATE INDEX sign_up_attempts_client_idx ON sign_up_attempts (client, expires_at);
