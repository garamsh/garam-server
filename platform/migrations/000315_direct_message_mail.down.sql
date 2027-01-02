SET LOCAL lock_timeout = '5s';

DROP TRIGGER direct_messages_clear_inbox ON direct_messages;
DROP FUNCTION direct_messages_clear_inbox();
DROP TABLE direct_message_mail;
