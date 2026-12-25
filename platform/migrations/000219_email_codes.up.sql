-- Signing up, and replacing a forgotten password, with a code mailed to
-- an address, and the browsers a person signed in on with a password
-- (garam ADR-0421).
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

-- A code is good with the flow the browser holds, and a row holds
-- neither: what is kept of the code is a hash of both. A row is kept a
-- day, to be counted.
CREATE TABLE email_codes (
    flow_hash    bytea       PRIMARY KEY CHECK (octet_length(flow_hash) = 32),
    code_hash    bytea       NOT NULL CHECK (octet_length(code_hash) = 32),
    address_hash bytea       NOT NULL CHECK (octet_length(address_hash) = 32),
    -- The address without what stands after a `+`, for counting alone.
    count_hash   bytea       NOT NULL CHECK (octet_length(count_hash) = 32),
    -- Where it was asked for from, as sign_up_attempts has it, and '' both
    -- for a known browser of the address, which is counted apart.
    client       text        NOT NULL,
    network      text        NOT NULL,
    known        boolean     NOT NULL,
    tries        integer     NOT NULL DEFAULT 0 CHECK (tries >= 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    spent_at     timestamptz
);
CREATE INDEX email_codes_address_idx ON email_codes (address_hash);
CREATE INDEX email_codes_count_idx ON email_codes (count_hash, created_at);
CREATE INDEX email_codes_client_idx ON email_codes (client, created_at) WHERE client <> '';
CREATE INDEX email_codes_network_idx ON email_codes (network, created_at) WHERE network <> '';
CREATE INDEX email_codes_created_idx ON email_codes (created_at);

-- token_hash is the SHA-256 of a value the browser keeps, which opens
-- nothing.
CREATE TABLE known_browsers (
    token_hash   bytea       PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    kind         text        NOT NULL,
    value_hash   bytea       NOT NULL,
    last_used_at timestamptz NOT NULL,
    FOREIGN KEY (kind, value_hash) REFERENCES user_sign_ins (kind, value_hash) ON DELETE CASCADE
);
CREATE INDEX known_browsers_sign_in_idx ON known_browsers (kind, value_hash);
CREATE INDEX known_browsers_used_idx ON known_browsers (last_used_at);

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check CHECK (change IN ('password_changed', 'password_reset'));
