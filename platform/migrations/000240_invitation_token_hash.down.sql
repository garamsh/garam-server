-- A hash gives back no token, so no pending invitation can be opened by
-- the release before this one: they are deleted and have to be issued
-- again, and none is left for its hash to be presented as a token. An
-- accepted one is kept, as the record of where a membership came from.
DELETE FROM invitations WHERE accepted_at IS NULL;
ALTER TABLE invitations RENAME COLUMN token_hash TO token;
