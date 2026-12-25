-- Whose each password verification is (ADR-0415), beside the count of the
-- whole deployment.
--
-- What this does to stored rows: those there are belong to nobody, and
-- lapse within ten minutes. An api of before writes such rows too.
SET LOCAL lock_timeout = '5s';

-- client is the address a sign-in came from, as sign_up_attempts has it,
-- and '' for a password change. holder is a SHA-256 of the username and
-- the client, or of the session that changes its password: what is typed
-- as a username may be a password. name is one of the username alone, and
-- '' for a password change.
ALTER TABLE password_attempts
    ADD COLUMN client text NOT NULL DEFAULT '',
    ADD COLUMN holder text NOT NULL DEFAULT '',
    ADD COLUMN name text NOT NULL DEFAULT '';
CREATE INDEX password_attempts_client_idx ON password_attempts (client, expires_at);
CREATE INDEX password_attempts_holder_idx ON password_attempts (holder, expires_at);
CREATE INDEX password_attempts_name_idx ON password_attempts (name, expires_at);
