-- An organization's connecting of an email domain (ADR-0476 decision
-- 2), one row for each.
--
-- What this adds: email_domains, the index that lets one row of a name
-- hold it, and a trigger that ends an organization's rows as the
-- organization is deleted. A row has no key to its organization: it
-- stays, so that who had a name at any moment can be read and the name
-- can be taken off the mail service.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

CREATE TABLE email_domains (
    id uuid PRIMARY KEY,
    org_grn text NOT NULL,
    name text NOT NULL,
    proof text NOT NULL,
    receives boolean NOT NULL,
    records jsonb NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'connected', 'doubted', 'stopped', 'ended')),
    changes jsonb NOT NULL,
    found jsonb,
    created_at timestamptz NOT NULL,
    next_look_at timestamptz NOT NULL,
    looked_at timestamptz,
    pressed_at timestamptz,
    lost_since timestamptz,
    gone_since timestamptz,
    unanswered_since timestamptz,
    rival_id uuid,
    rival_since timestamptz,
    made_at_service boolean NOT NULL
);

CREATE UNIQUE INDEX email_domains_held ON email_domains (name)
    WHERE state IN ('connected', 'doubted', 'stopped');
CREATE INDEX email_domains_name ON email_domains (name);
CREATE INDEX email_domains_org ON email_domains (org_grn, created_at DESC);
CREATE INDEX email_domains_due ON email_domains (next_look_at) WHERE state <> 'ended';

CREATE FUNCTION email_domains_end_with_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE email_domains SET state = 'ended',
        changes = changes || jsonb_build_array(jsonb_build_object('state', 'ended', 'at', now()))
    WHERE org_grn = OLD.grn AND state <> 'ended';
    RETURN OLD;
END $$;

CREATE TRIGGER email_domains_end_with_org AFTER DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION email_domains_end_with_org();
