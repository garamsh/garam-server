-- How a person signs in leads to their account from a row of its own, and
-- an account's identifier is drawn and says nothing (garam ADR-0421).
--
-- What this does to stored rows: an account keeps its identifier and gets
-- the row of the way it signs in, read off that identifier. It stops and
-- changes nothing where one has a shape it does not know. A nickname that
-- is the provider's subject becomes 'User'.
SET LOCAL lock_timeout = '5s';
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

CREATE TABLE user_sign_ins (
    kind       text        NOT NULL CHECK (kind IN ('google', 'apple', 'username', 'email')),
    -- SHA-256 of the provider's subject, the username or the address.
    value_hash bytea       NOT NULL CHECK (octet_length(value_hash) = 32),
    user_grn   text        NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (kind, value_hash)
);
CREATE INDEX user_sign_ins_user_idx ON user_sign_ins (user_grn);

INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at)
SELECT kind, sha256(convert_to(value, 'UTF8')), grn, created_at
FROM (
    SELECT u.grn, u.created_at,
           CASE WHEN id ~ '^local-.+$' THEN 'username'
                WHEN id ~ '^apple-[0-9a-f]{32}$' THEN 'apple'
                WHEN id ~ '^[0-9]+$' THEN 'google' END AS kind,
           CASE WHEN id ~ '^local-.+$' THEN substr(id, length('local-') + 1) ELSE id END AS value
    FROM users u, LATERAL (SELECT CASE WHEN u.grn LIKE 'grn:root/iam/user/%'
                                       THEN substr(u.grn, length('grn:root/iam/user/') + 1) END AS id) i
) known
WHERE kind IS NOT NULL;

DO $$
DECLARE
    unknown bigint := (SELECT count(*) FROM users) - (SELECT count(*) FROM user_sign_ins);
BEGIN
    IF unknown <> 0 THEN
        RAISE EXCEPTION '% accounts have an identifier that does not say how they sign in; nothing was changed', unknown;
    END IF;
END;
$$;

UPDATE users u SET nickname = 'User', updated_at = now()
FROM user_sign_ins s
WHERE s.user_grn = u.grn AND s.kind IN ('google', 'apple')
  AND u.nickname = substr(u.grn, length('grn:root/iam/user/') + 1);

-- Whether the person confirmed their age where the login was started.
ALTER TABLE oauth_states ADD COLUMN age_confirmed boolean NOT NULL DEFAULT false;
