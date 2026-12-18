-- garam's issuer serves the authorization code flow with PKCE to the
-- clients a deployment registers (garam ADR 0339). One row is one code
-- in flight: its hash, the sign-in it was issued on, and what a token
-- request must present again to spend it. A token request deletes the
-- row before it checks anything, so a code buys one answer; it lives a
-- minute, and issuing one sweeps the lapsed. Deleting the sign-in
-- deletes its codes.
CREATE TABLE oauth_authorization_codes (
    code_hash      text PRIMARY KEY,
    session_id     uuid NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    client_id      text NOT NULL,
    redirect_uri   text NOT NULL,
    code_challenge text NOT NULL,
    nonce          text NOT NULL,
    scope          text NOT NULL,
    expires_at     timestamptz NOT NULL
);

CREATE INDEX oauth_authorization_codes_expires_at_idx ON oauth_authorization_codes (expires_at);
CREATE INDEX oauth_authorization_codes_session_id_idx ON oauth_authorization_codes (session_id);
