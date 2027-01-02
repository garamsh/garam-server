-- What was read in Slack is deleted, and the conversations that were given
-- it are forgotten first.
SET LOCAL lock_timeout = '5s';

DELETE FROM slack_words_given;
DROP TABLE slack_words_gone;
DROP TABLE slack_words_given;
DROP TABLE slack_words;
DROP TABLE slack_calls;
DROP TABLE slack_threads;
DROP FUNCTION slack_conversation_goes();
