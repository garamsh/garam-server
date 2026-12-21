DROP TABLE invitation_mail_sends;
DROP TABLE mail_suppressions;
DROP TABLE sign_in_addresses;
ALTER TABLE invitations DROP COLUMN email_hash;
