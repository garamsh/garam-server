SET LOCAL lock_timeout = '5s';

ALTER TABLE bot_chat_cards DROP COLUMN automation_id;

DROP TRIGGER bot_automations_clear_declaration ON bot_declarations;
DROP FUNCTION bot_automations_clear_declaration();
DROP TABLE bot_automations;
DROP FUNCTION bot_automations_stay_whose();
DROP FUNCTION bot_automations_take_card_back();
