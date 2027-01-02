SET LOCAL lock_timeout = '5s';
DROP TRIGGER direct_messages_clear_declaration ON bot_declarations;
DROP TRIGGER direct_messages_clear_seat ON bot_seats;
DROP TRIGGER direct_messages_clear_registration ON registered_bots;
DROP TRIGGER direct_messages_mark_rises ON direct_messages;
DROP TRIGGER direct_messages_marked ON direct_messages;
DROP TABLE direct_messages;
DROP FUNCTION direct_messages_clear_row();
DROP FUNCTION direct_messages_clear(text);
