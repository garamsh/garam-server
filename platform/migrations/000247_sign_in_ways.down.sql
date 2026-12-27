-- An account with more than one way to sign in keeps them all.
SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_sign_in_is_named,
    DROP COLUMN by_sign_in,
    DROP COLUMN sign_in_kind,
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled', 'deleted')) NOT VALID;

DROP TABLE sign_in_grants;
DROP TABLE held_sign_ins;
ALTER TABLE oauth_states DROP COLUMN add_for;
ALTER TABLE device_authorizations DROP COLUMN signed_in_by;
ALTER TABLE sessions DROP COLUMN signed_in_by;

DROP INDEX user_sign_ins_user_kind_idx;
CREATE INDEX user_sign_ins_user_idx ON user_sign_ins (user_grn);

INSERT INTO sign_in_addresses (user_grn, address_hash, recorded_at)
SELECT DISTINCT ON (user_grn) user_grn, address_hash, now() FROM user_sign_ins
WHERE address_hash IS NOT NULL AND NOT address_relayed ORDER BY user_grn, created_at
ON CONFLICT (user_grn) DO UPDATE SET address_hash = EXCLUDED.address_hash, recorded_at = EXCLUDED.recorded_at;
ALTER TABLE user_sign_ins DROP COLUMN address_relayed, DROP COLUMN address_hash;
