-- Member approvals lose the request they rest on and read as an
-- administrator's; the isolation a host reported goes.
ALTER TABLE agent_supervisors DROP COLUMN isolation;
DROP INDEX agent_enrollments_bot_request_idx;
ALTER TABLE agent_enrollments DROP COLUMN bot_request_id;
