DROP TRIGGER chat_settings_of_personal_bot_end ON personal_bots;
DROP FUNCTION chat_settings_of_personal_bot_end();
DROP TRIGGER chat_settings_of_registration_end ON registered_bots;
DROP FUNCTION chat_settings_of_registration_end();
DROP TRIGGER chat_settings_of_declaration_end ON bot_declarations;
DROP FUNCTION chat_settings_of_declaration_end();
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_chat_settings DROP COLUMN suggest_off;
