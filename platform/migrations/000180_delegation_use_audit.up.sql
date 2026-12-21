-- A bot's token presented at one of garam's routes is a credential event
-- (ADR-0374 decision 3): the use of it garam refused, with the owner the
-- token spoke for and the device that asked, as the exchange's events
-- name them.
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_action;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_action
    CHECK (action IN ('issue', 'renew', 'use'));

-- A send a bot made for its owner names the owner beside the bot, the
-- sender.
ALTER TABLE audit_send_events ADD COLUMN owner_grn text;
