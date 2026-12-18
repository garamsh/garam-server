-- The trusted signers an organization keeps for its clusters
-- (garam-server#45, cluster-connection DECL-17): the spec of mvmd's
-- TrustPolicy named default, which every declarations answer to the
-- organization's instances carries. It holds public keys, certificates
-- and identities and no secret. An organization keeping none has no
-- row. The row goes with its organization.
CREATE TABLE org_trust_policies (
    org_grn    text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    policy     jsonb NOT NULL CHECK (jsonb_typeof(policy) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT now()
);
