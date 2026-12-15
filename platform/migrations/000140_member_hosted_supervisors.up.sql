-- A member hosts on their own PC the bot an organization asked them to
-- create (ADR-0315). Their acceptance of the request is the approval:
-- no administrator approves the host a second time. Such an approval
-- names the request it rests on, and spending it reads that request
-- again, accepted and its person still a member.
--
-- `bot_request_id` is the request a member's approval rests on, and
-- null on an administrator's. It is not named `request_id`, which is
-- the host's own identifier for its approval (000031). Deleting a
-- request deletes the approvals that rest on it and, by 000031's
-- cascade, their supervisors.
--
-- `isolation` is how the PC hosting a supervisor's agent isolates it,
-- as the desktop last reported it: `isolated`, `on_this_pc`, or
-- `unknown` before any report and for a host that never reports one.
-- It is shown to the organization and never enforced, as a registered
-- bot's is (ADR-0251).
--
-- What this does to stored rows: every approval reads as an
-- administrator's and every supervisor's isolation as unknown.
ALTER TABLE agent_enrollments
    ADD COLUMN bot_request_id uuid REFERENCES bot_creation_requests (id) ON DELETE CASCADE;

CREATE INDEX agent_enrollments_bot_request_idx
    ON agent_enrollments (bot_request_id) WHERE bot_request_id IS NOT NULL;

ALTER TABLE agent_supervisors
    ADD COLUMN isolation text NOT NULL DEFAULT 'unknown'
        CHECK (isolation IN ('isolated', 'on_this_pc', 'unknown'));
