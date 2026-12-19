DELETE FROM connection_allowed_bots WHERE bot_grn NOT IN (SELECT grn FROM bots);
ALTER TABLE connection_allowed_bots
    ADD CONSTRAINT connection_allowed_bots_bot_grn_fkey FOREIGN KEY (bot_grn) REFERENCES bots (grn) ON DELETE CASCADE;

UPDATE apps
SET machine_operations = array_remove(machine_operations, 'POST /cluster-connection/v1alpha1/connections/token')
WHERE slug IN ('garam-bot-connector', 'garam-default-cluster');

DROP TABLE audit_connection_tokens;
