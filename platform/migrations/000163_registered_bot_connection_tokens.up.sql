-- A registered bot's PC asks for an app connection's access token with
-- the bot's own credential (garam ADR-0346), through no record and for
-- no Sandbox, so each of its issues and refusals is recorded with the
-- bot and the connection alone, beside the cluster's.
ALTER TABLE audit_connection_tokens
    ALTER COLUMN instance_grn DROP NOT NULL,
    ALTER COLUMN sandbox_namespace DROP NOT NULL,
    ALTER COLUMN sandbox_name DROP NOT NULL,
    ALTER COLUMN sandbox_uid DROP NOT NULL,
    ADD CONSTRAINT audit_connection_tokens_place CHECK (
        (instance_grn IS NULL AND sandbox_namespace IS NULL AND sandbox_name IS NULL AND sandbox_uid IS NULL)
        OR (instance_grn IS NOT NULL AND sandbox_namespace IS NOT NULL AND sandbox_name IS NOT NULL
            AND sandbox_uid IS NOT NULL));
