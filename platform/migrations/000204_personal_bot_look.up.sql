-- The look a personal bot is drawn with (garam ADR-0403), and the look
-- its errand keeps as it was when the bot was picked (ADR-0395
-- decision 9): the names of its parts, null where its PC declared none.
-- No decision reads either.
--
-- The errands are locked first, as where one is made. A lock that is
-- not had in 5 seconds is given up, so that nobody queues behind the
-- wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_errands ADD COLUMN bot_look jsonb CHECK (jsonb_typeof(bot_look) = 'object');
ALTER TABLE personal_bots ADD COLUMN look jsonb CHECK (jsonb_typeof(look) = 'object');
