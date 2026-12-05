-- Organizations register apps (ADR-0192 decisions 2 and 3).

-- Every slug ever taken, kept after its app is deleted, so none is
-- reused. It references nothing, so no cascade removes a row.
CREATE TABLE app_slugs (
    slug text PRIMARY KEY
);

INSERT INTO app_slugs (slug) SELECT slug FROM apps;

CREATE FUNCTION app_slug_taken() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    INSERT INTO app_slugs (slug) VALUES (NEW.slug);
    RETURN NULL;
END
$$;

CREATE TRIGGER apps_slug_taken
    AFTER INSERT ON apps
    FOR EACH ROW
    EXECUTE FUNCTION app_slug_taken();

-- A submission the platform has not decided: what publication, or a
-- public app's changed request, asks for. review_number counts the
-- submissions and approved_number is the last one approved.
ALTER TABLE apps
    ADD COLUMN review_number integer NOT NULL DEFAULT 0,
    ADD COLUMN approved_number integer NOT NULL DEFAULT 0,
    ADD COLUMN review_actions text[],
    ADD COLUMN review_bot_hosting boolean,
    ADD COLUMN rejection_reason text NOT NULL DEFAULT '',
    -- Set once its deletion began; no organization installs it then.
    ADD COLUMN retiring boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT apps_review_whole
        CHECK ((review_actions IS NULL) = (review_bot_hosting IS NULL));

-- The requested actions an installation's owner accepted, each held as
-- a permit (ADR-0192 decision 4).
ALTER TABLE installations
    ADD COLUMN accepted_actions text[] NOT NULL DEFAULT '{}';

UPDATE installations n SET accepted_actions = a.requested_actions
FROM apps a WHERE a.grn = n.app_grn;

-- The public keys a registered app's owner set (ADR-0192 decision 5).
-- Withdrawing one deletes its row, and its tokens go with it.
CREATE TABLE app_keys (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    app_grn    text NOT NULL REFERENCES apps (grn) ON DELETE CASCADE,
    kid        text NOT NULL,
    public_jwk text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT app_keys_kid_unique UNIQUE (app_grn, kid)
);

-- The tokens of an installation an app key was exchanged for. Only the
-- hash is stored.
CREATE TABLE installation_tokens (
    token_hash       text PRIMARY KEY,
    installation_grn text NOT NULL REFERENCES installations (grn) ON DELETE CASCADE,
    key_id           bigint NOT NULL REFERENCES app_keys (id) ON DELETE CASCADE,
    issued_at        timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL
);

CREATE INDEX installation_tokens_installation_idx
    ON installation_tokens (installation_grn, expires_at);
CREATE INDEX installation_tokens_key_idx ON installation_tokens (key_id);
