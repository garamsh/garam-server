-- An organization no longer asks a member to create a bot, to host one
-- on their PC, or to register one (garam ADR-0335). A bot joins an
-- organization one of two ways: the organization creates it on a
-- cluster it registered, or its owner applies to register a personal
-- bot that runs on their own PC and an administrator accepts. So:
--
-- * bot_creation_requests (000112) goes.
-- * bot_enrollments.bot_request_id (000140) goes. A supervisor a
--   member's approval registered stays as it is and reads as one its
--   approver approved; an administrator ends it with
--   revokeBotSupervisor. bot_supervisors.isolation (000140) stays: the
--   supervisor listing still answers it.
-- * A registration is never an invitation (000109): the `invited`
--   state, `started_by` (always `owner` now) and `runs_on` (always the
--   owner's PC now) go.
--
-- This is lossy: the requests and the invitations nobody answered go.
-- Before it is applied where the rows are real, count them:
--   SELECT count(*) FROM bot_creation_requests;
--   SELECT count(*) FROM bot_enrollments WHERE bot_request_id IS NOT NULL;
--   SELECT count(*) FROM registered_bots WHERE state = 'invited';
-- An invitation never held a bot or mail, and only an active
-- registration is a principal (000139), so deleting one marks nothing
-- in the policy service.
DELETE FROM registered_bots WHERE state = 'invited';

ALTER TABLE registered_bots
    DROP CONSTRAINT registered_bots_check,
    DROP CONSTRAINT registered_bots_state_check,
    DROP COLUMN started_by,
    DROP COLUMN runs_on,
    ADD CONSTRAINT registered_bots_state_check CHECK (state IN ('requested', 'active', 'ended')),
    ADD CONSTRAINT registered_bots_offer_check
        CHECK (state = 'ended' OR (isolation IS NOT NULL AND soul IS NOT NULL AND soul_version IS NOT NULL));

ALTER TABLE bot_enrollments DROP COLUMN bot_request_id;

DROP TABLE bot_creation_requests;
