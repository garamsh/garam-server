-- A person's devices and what they sealed for each other (ADR-0447). The
-- documents are held as the bytes that were signed. Every table hangs
-- from users, so erasing an account takes its rows.
--
-- What this does to stored rows: nothing. The tables are new.
SET LOCAL lock_timeout = '5s';

-- The head of a person's list. Every write of the channel locks this row
-- first, which orders two that meet.
CREATE TABLE remote_lists (
    owner_grn text PRIMARY KEY REFERENCES users (grn) ON DELETE CASCADE,
    list_id bytea NOT NULL CHECK (octet_length(list_id) = 32),
    sequence bigint NOT NULL CHECK (sequence >= 1),
    hash bytea NOT NULL CHECK (octet_length(hash) = 32)
);

CREATE TABLE remote_list_entries (
    owner_grn text NOT NULL REFERENCES remote_lists (owner_grn) ON DELETE CASCADE,
    sequence bigint NOT NULL CHECK (sequence >= 1),
    hash bytea NOT NULL CHECK (octet_length(hash) = 32),
    document bytea NOT NULL CHECK (octet_length(document) BETWEEN 1 AND 16384),
    signature bytea NOT NULL CHECK (octet_length(signature) = 64),
    PRIMARY KEY (owner_grn, sequence)
);

-- What the entries say of each device that was ever listed. A removed one
-- stays, since its ID is never listed again.
CREATE TABLE remote_devices (
    owner_grn text NOT NULL REFERENCES remote_lists (owner_grn) ON DELETE CASCADE,
    device_id bytea NOT NULL CHECK (octet_length(device_id) = 32),
    kind text NOT NULL CHECK (kind IN ('pc', 'phone', 'browser')),
    role text NOT NULL CHECK (role IN ('host', 'viewer', 'both')),
    identity_key bytea NOT NULL CHECK (octet_length(identity_key) = 65),
    -- The key that signs entries. A browser signs none.
    approval_key bytea CHECK (octet_length(approval_key) = 65),
    added_sequence bigint NOT NULL,
    removed_sequence bigint CHECK (removed_sequence > added_sequence),
    -- The session that claimed the device. A session is one device's, and
    -- an ended one leaves the device unclaimed.
    session_id uuid CONSTRAINT remote_devices_session_key UNIQUE REFERENCES sessions (id) ON DELETE SET NULL,
    CHECK (session_id IS NULL OR removed_sequence IS NULL),
    CHECK (kind = 'browser' OR approval_key IS NOT NULL),
    PRIMARY KEY (owner_grn, device_id)
);

-- The newest key document of a device.
CREATE TABLE remote_key_documents (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    sequence bigint NOT NULL CHECK (sequence >= 1),
    document bytea NOT NULL CHECK (octet_length(document) BETWEEN 1 AND 16384),
    signature bytea NOT NULL CHECK (octet_length(signature) = 64),
    PRIMARY KEY (owner_grn, device_id),
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);

-- What a person's open approval carries, for two minutes. A part is
-- written once, and a new approval takes the place of the one before.
CREATE TABLE remote_approvals (
    owner_grn text PRIMARY KEY REFERENCES users (grn) ON DELETE CASCADE,
    approval_id bytea NOT NULL CHECK (octet_length(approval_id) = 16),
    way text NOT NULL CHECK (way IN ('qr', 'numbers')),
    expires_at timestamptz NOT NULL,
    listed_offer bytea CHECK (octet_length(listed_offer) BETWEEN 1 AND 16384),
    listed_signature bytea CHECK (octet_length(listed_signature) = 64),
    new_commitment bytea CHECK (octet_length(new_commitment) = 32),
    new_offer bytea CHECK (octet_length(new_offer) BETWEEN 1 AND 16384),
    new_signature bytea CHECK (octet_length(new_signature) = 64),
    proof bytea CHECK (octet_length(proof) = 32),
    CHECK ((listed_offer IS NULL) = (listed_signature IS NULL)),
    CHECK ((new_offer IS NULL) = (new_signature IS NULL))
);

-- An envelope until its recipient took it or it ends. Of a kept one that
-- ended the head alone stays, for 30 days.
CREATE TABLE remote_envelopes (
    owner_grn text NOT NULL,
    recipient_id bytea NOT NULL,
    sender_id bytea NOT NULL,
    class text NOT NULL CHECK (class IN ('kept', 'live', 'latest')),
    number bigint NOT NULL CHECK (number >= 1),
    -- NULL for a latest one that has no end.
    ends_at timestamptz CHECK (ends_at IS NOT NULL OR class = 'latest'),
    head bytea NOT NULL CHECK (octet_length(head) BETWEEN 1 AND 16384),
    signature bytea NOT NULL CHECK (octet_length(signature) = 64),
    ciphertext bytea CHECK (octet_length(ciphertext) IN (1040, 4112, 16400, 65552)),
    CHECK (class = 'kept' OR ciphertext IS NOT NULL),
    PRIMARY KEY (owner_grn, recipient_id, sender_id, class, number),
    FOREIGN KEY (owner_grn, recipient_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE,
    FOREIGN KEY (owner_grn, sender_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);
-- Of a latest one only the newest of its sender and recipient is held.
CREATE UNIQUE INDEX remote_envelopes_latest_key ON remote_envelopes (owner_grn, recipient_id, sender_id)
    WHERE class = 'latest';
CREATE INDEX remote_envelopes_ends_idx ON remote_envelopes (ends_at);
CREATE INDEX remote_envelopes_sender_idx ON remote_envelopes (owner_grn, sender_id);

-- A browser's signed leaving, kept from its approval and handed to the
-- other devices once the browser is signed out.
CREATE TABLE remote_leavings (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    document bytea NOT NULL CHECK (octet_length(document) BETWEEN 1 AND 16384),
    signature bytea NOT NULL CHECK (octet_length(signature) = 64),
    released_at timestamptz,
    PRIMARY KEY (owner_grn, device_id),
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);
