-- The key a person's browser seals unsaved Cowork writing with
-- (ADR-0440): one for each person in each organization, sealed under the
-- organization's space key and never in plaintext. It goes with the
-- membership, and so with the account and with the organization.
--
-- What this does to stored rows: none. The table begins empty.
SET LOCAL lock_timeout = '5s';

CREATE TABLE cowork_draft_keys (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL,
    user_grn    text NOT NULL,
    draft_key  bytea NOT NULL,
    key_version integer NOT NULL,
    UNIQUE (org_grn, user_grn),
    FOREIGN KEY (org_grn, user_grn) REFERENCES org_members (org_grn, user_grn) ON DELETE CASCADE,
    CONSTRAINT cowork_draft_keys_sealed_check CHECK (
        key_version > 0 AND octet_length(draft_key) >= 34
            AND substring(draft_key FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX cowork_draft_keys_user_idx ON cowork_draft_keys (user_grn);

-- A version of an organization's key stays while a draft key is under
-- it, whoever deletes it: a release that does not know this table finds
-- the version without a row. It goes with its organization.
CREATE FUNCTION space_key_kept_for_draft_keys() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.org_grn IS NOT NULL AND EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn)
        AND EXISTS (SELECT 1 FROM cowork_draft_keys WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
    THEN
        RETURN NULL;
    END IF;
    RETURN OLD;
END
$$;
CREATE TRIGGER space_key_kept_for_draft_keys BEFORE DELETE ON cowork_space_keys
    FOR EACH ROW EXECUTE FUNCTION space_key_kept_for_draft_keys();
