DROP TRIGGER agents_state_since ON agents;
DROP FUNCTION agents_state_since();
DROP TABLE agent_events;
ALTER TABLE agents DROP COLUMN runtime_since, DROP COLUMN provisioning_since;
