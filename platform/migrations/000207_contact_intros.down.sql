-- Every introduction somebody wrote and every team's contact are lost.
SET LOCAL lock_timeout = '5s';
DROP FUNCTION team_contact_receives(text, text);
ALTER TABLE groups DROP COLUMN contact_grn;
DROP TRIGGER contact_intro_clear_declaration ON bot_declarations;
DROP TRIGGER contact_intro_clear_registration ON registered_bots;
DROP TRIGGER contact_intro_clear_group ON groups;
DROP TRIGGER contact_intro_clear_member ON org_members;
DROP FUNCTION contact_intro_clear();
DROP TABLE contact_intros;
