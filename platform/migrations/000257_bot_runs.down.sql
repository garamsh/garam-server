SET LOCAL lock_timeout = '5s';

DROP TRIGGER bot_run_ends_with_turn ON bot_chat_turns;
DROP TRIGGER bot_run_goes_with_turn ON bot_chat_turns;
DROP FUNCTION bot_run_follows_turn();
DROP TABLE bot_run_places;
DROP TABLE bot_run_askers;
DROP TABLE bot_runs;
DROP FUNCTION bot_runs_only_forward();

UPDATE apps
SET machine_operations = array_remove(machine_operations, 'GET /bots/{bot}/runs/{run}')
WHERE slug = 'garam-bot-connector';
