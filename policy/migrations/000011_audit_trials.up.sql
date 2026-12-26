SET LOCAL lock_timeout = '5s';

-- A policy tried without being stored (ADR-0430). It is kept apart from
-- audit_records, so that a binary which predates it reads none of them
-- and nothing that counts denials counts one. Its ids come from the same
-- sequence, so one page orders both. No column holds the policy's text
-- or the request's context.
CREATE TABLE audit_trials (
    id        bigint PRIMARY KEY DEFAULT nextval('audit_records_id_seq'),
    org_grn   text NOT NULL,
    first_at  timestamptz NOT NULL DEFAULT now(),
    last_at   timestamptz NOT NULL DEFAULT now(),
    count     bigint NOT NULL DEFAULT 1 CHECK (count > 0),
    service   text NOT NULL,
    asker     text NOT NULL CHECK (octet_length(asker) <= 512),
    subject   text NOT NULL CHECK (octet_length(subject) <= 512),
    actor     text CHECK (octet_length(actor) <= 512),
    action    text NOT NULL CHECK (octet_length(action) <= 512),
    resource  text NOT NULL CHECK (octet_length(resource) <= 512),
    replaced  text CHECK (octet_length(replaced) <= 512),
    decided_now     text NOT NULL CHECK (decided_now IN ('allow', 'deny', 'unknown')),
    decided_applied text NOT NULL CHECK (decided_applied IN ('allow', 'deny', 'unknown')),
    identity  text NOT NULL,
    bucket    bigint NOT NULL
);

CREATE UNIQUE INDEX audit_trial_collapse
    ON audit_trials (org_grn, identity, bucket);
CREATE INDEX audit_trial_page ON audit_trials (org_grn, id DESC);
CREATE INDEX audit_trial_last ON audit_trials (org_grn, last_at);
CREATE INDEX audit_trial_swept ON audit_trials (last_at);

CREATE FUNCTION audit_trials_forget_org() RETURNS trigger AS $$
BEGIN
    DELETE FROM audit_trials WHERE org_grn = NEW.entity_id;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_trials_org_deleted
    AFTER INSERT OR UPDATE ON entities
    FOR EACH ROW
    WHEN (NEW.entity_type = 'Iam::Org' AND NEW.document IS NULL)
    EXECUTE FUNCTION audit_trials_forget_org();
