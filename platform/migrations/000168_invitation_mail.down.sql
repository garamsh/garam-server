-- Mailing an invitation goes with its tables and column.
DROP TABLE IF EXISTS mail_suppressions;
DROP TABLE IF EXISTS email_bindings;
ALTER TABLE invitations DROP COLUMN IF EXISTS email_hash;
