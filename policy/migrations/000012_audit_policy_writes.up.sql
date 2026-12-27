SET LOCAL lock_timeout = '5s';

-- A policy is renamed and deactivated (ADR-0456), and the audit's read
-- takes the writes of one policy.
ALTER TABLE audit_records DROP CONSTRAINT audit_records_check;
ALTER TABLE audit_records ADD CONSTRAINT audit_records_check CHECK (
    (kind = 'write'
        AND service IS NOT NULL AND action IS NOT NULL
        AND resource IS NOT NULL
        AND outcome IN ('created', 'version-added', 'activated',
                        'rolled-back', 'removed', 'renamed', 'deactivated')
        AND count = 1 AND identity IS NULL AND bucket IS NULL)
    OR (kind = 'denial'
        AND service IS NOT NULL AND subject IS NOT NULL
        AND action IS NOT NULL AND resource IS NOT NULL
        AND outcome = 'deny'
        AND octet_length(subject) <= 512
        AND octet_length(action) <= 512
        AND octet_length(resource) <= 512
        AND identity IS NOT NULL AND bucket IS NOT NULL)
    OR (kind = 'denial-overflow'
        AND service IS NULL AND subject IS NULL AND action IS NULL
        AND resource IS NULL AND outcome IS NULL
        AND policy_ids = '{}' AND identity IS NULL
        AND bucket IS NOT NULL)
);

CREATE INDEX audit_policy_writes
    ON audit_records (org_grn, resource, id DESC) WHERE kind = 'write';
