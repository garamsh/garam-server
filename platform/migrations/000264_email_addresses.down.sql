SET LOCAL lock_timeout = '5s';

DROP TRIGGER addresses_follow_their_domain ON email_domains;
DROP FUNCTION addresses_follow_their_domain();
DROP TRIGGER ended_registration_answers_no_more ON registered_bots;
DROP TRIGGER removed_registration_answers_no_more ON registered_bots;
DROP FUNCTION ended_registration_answers_no_more();
DROP TRIGGER team_reads_no_more ON groups;
DROP FUNCTION team_reads_no_more();
DROP TRIGGER member_answers_no_more_left ON org_members;
DROP TRIGGER member_answers_no_more_suspended ON org_members;
DROP FUNCTION member_answers_no_more();

DROP TABLE bot_answerers;
DROP TABLE email_readers;
DROP TABLE email_settings;
DROP TABLE email_address_holders;
DROP TABLE email_addresses;
DROP TABLE email_org_states;
