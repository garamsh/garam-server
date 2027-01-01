SET LOCAL lock_timeout = '5s';

DROP TRIGGER bot_automations_clear_declaration ON bot_declarations;
DROP FUNCTION bot_automations_clear_declaration();
DROP TABLE bot_automations;
DROP FUNCTION bot_automations_stay_whose();
