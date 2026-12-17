-- What a person chose for themselves (which desktop notifications are
-- raised), kept with the account so it follows them to any computer.
-- A key the document lacks reads as its default, so a person who chose
-- nothing holds '{}'. No outbox trigger watches an update of users.
ALTER TABLE users
    ADD COLUMN preferences jsonb NOT NULL DEFAULT '{}';
