DELETE FROM audit_connection_tokens WHERE instance_grn IS NULL;

ALTER TABLE audit_connection_tokens
    DROP CONSTRAINT audit_connection_tokens_place,
    ALTER COLUMN instance_grn SET NOT NULL,
    ALTER COLUMN sandbox_namespace SET NOT NULL,
    ALTER COLUMN sandbox_name SET NOT NULL,
    ALTER COLUMN sandbox_uid SET NOT NULL;
