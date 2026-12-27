-- An invitation's token admits its holder, so the row keeps its SHA-256
-- alone (ADR-0439). The rows already there are moved to their hash, so
-- a link already handed out still opens its invitation.

SET LOCAL lock_timeout = '5s';

UPDATE invitations SET token = encode(sha256(convert_to(token, 'UTF8')), 'hex');
ALTER TABLE invitations RENAME COLUMN token TO token_hash;
