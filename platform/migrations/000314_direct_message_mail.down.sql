SET LOCAL lock_timeout = '5s';

DROP TRIGGER direct_messages_mark ON direct_messages;
DROP FUNCTION direct_messages_mark();
DROP TABLE direct_message_mail;
