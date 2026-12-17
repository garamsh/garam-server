-- A bot refused past its plan's cap of concurrent bots is told to the
-- organization once for each refusal, naming the bot, as a stop of its
-- workspace for its egress is (garam#2744).

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit', 'concurrent-bot-cap'));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind IN ('egress-limit', 'concurrent-bot-cap')) = (bot_id <> ''));
