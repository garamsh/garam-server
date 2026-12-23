-- Every piece of a team's mail and every answer is lost.
SET LOCAL lock_timeout = '5s';
DROP VIEW team_mail_read;
DROP TRIGGER team_mail_clear_declaration ON bot_declarations;
DROP TRIGGER team_mail_clear_registration ON registered_bots;
DROP TRIGGER team_mail_clear_user ON users;
DROP FUNCTION team_mail_clear_row();
DROP FUNCTION team_mail_clear(text);
DROP TABLE team_mail;
