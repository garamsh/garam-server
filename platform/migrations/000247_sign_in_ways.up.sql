-- A person adds and takes off ways to sign in, and a proven sign-in with
-- no account waits for its person to decide (garam ADR-0462, ADR-0453).
--
-- What this does to stored rows: each way takes the address the account
-- kept, as an account has one way so far. A session, and an approval of
-- a device, keeps no way it came by, which counts as any.
SET LOCAL lock_timeout = '5s';

ALTER TABLE user_sign_ins
    -- SHA-256 of the address the way's provider verified at the last
    -- sign-in by it, or of the way's own.
    ADD COLUMN address_hash bytea CHECK (octet_length(address_hash) = 32),
    -- Apple's own address, which no invitation is matched by.
    ADD COLUMN address_relayed boolean NOT NULL DEFAULT false;
UPDATE user_sign_ins w SET address_hash = a.address_hash
FROM sign_in_addresses a WHERE a.user_grn = w.user_grn;
CREATE INDEX user_sign_ins_address_idx ON user_sign_ins (address_hash) WHERE address_hash IS NOT NULL;

-- An account has one way of a kind at most.
DROP INDEX user_sign_ins_user_idx;
CREATE UNIQUE INDEX user_sign_ins_user_kind_idx ON user_sign_ins (user_grn, kind);

-- sign_in_addresses is read by nothing from here. It stays for the
-- release before this one, which runs beside it while this rolls out.

ALTER TABLE sessions
    ADD COLUMN signed_in_by text CHECK (signed_in_by IN ('google', 'apple', 'username', 'email'));
ALTER TABLE device_authorizations
    ADD COLUMN signed_in_by text CHECK (signed_in_by IN ('google', 'apple', 'username', 'email'));

-- A login that proves a way to add names the sign-in it was started on.
ALTER TABLE oauth_states ADD COLUMN add_for uuid REFERENCES sessions (id) ON DELETE CASCADE;
CREATE INDEX oauth_states_add_for_idx ON oauth_states (add_for) WHERE add_for IS NOT NULL;

-- What a provider proved and no account was made of. It holds no token
-- of the provider and no address. token_hash is the SHA-256 of what the
-- browser holds.
CREATE TABLE held_sign_ins (
    token_hash      bytea       PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    kind            text        NOT NULL CHECK (kind IN ('google', 'apple')),
    value_hash      bytea       NOT NULL CHECK (octet_length(value_hash) = 32),
    former_grn      text,
    nickname        text        NOT NULL,
    address_hash    bytea       CHECK (octet_length(address_hash) = 32),
    address_relayed boolean     NOT NULL,
    -- Whether the provider vouches for the address, so that the accounts
    -- it finds are told.
    address_vouched boolean     NOT NULL,
    return_path     text        NOT NULL CHECK (octet_length(return_path) <= 2048),
    add_for         uuid        REFERENCES sessions (id) ON DELETE CASCADE,
    expires_at      timestamptz NOT NULL
);
CREATE INDEX held_sign_ins_expires_idx ON held_sign_ins (expires_at);
CREATE INDEX held_sign_ins_add_for_idx ON held_sign_ins (add_for) WHERE add_for IS NOT NULL;

-- What garam asks a provider to revoke its access with, sealed, for a
-- deletion asked for on the sign-in it came with.
CREATE TABLE sign_in_grants (
    session_id   uuid        PRIMARY KEY REFERENCES sessions (id) ON DELETE CASCADE,
    sealed_token bytea       NOT NULL,
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sign_in_grants_expires_idx ON sign_in_grants (expires_at);

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled', 'deleted',
                          'sign_in_added', 'sign_in_removed')),
    ADD COLUMN sign_in_kind text,
    -- The sign-in the change was made on, which is not told of it.
    ADD COLUMN by_sign_in   uuid,
    -- An event the way down left without its kind stays as it is.
    ADD CONSTRAINT audit_account_events_sign_in_is_named
        CHECK ((change IN ('sign_in_added', 'sign_in_removed')) = (sign_in_kind IS NOT NULL)) NOT VALID;
