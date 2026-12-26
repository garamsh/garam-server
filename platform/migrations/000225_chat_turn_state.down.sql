SET LOCAL lock_timeout = '5s';

DROP TRIGGER bot_chat_turns_forget_dropped ON bot_chat_turns;
DROP FUNCTION bot_chat_turn_forget_dropped();
DROP TRIGGER bot_chat_turns_announce_change ON bot_chat_turns;
DROP TRIGGER bot_chat_turns_announce_gone ON bot_chat_turns;
DROP FUNCTION bot_chat_turn_announce();
DROP TABLE bot_chat_gone_turns;
ALTER TABLE bot_chat_turns DROP COLUMN watched_until, DROP COLUMN stopped_at;
