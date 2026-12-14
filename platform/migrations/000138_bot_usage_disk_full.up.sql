-- A bot whose workspace its place stopped because it filled the disk its
-- organization's plan gives it is told to the organization once for each
-- stop, naming the bot, as a stop for its egress is (garam#2747).

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit', 'concurrent-bot-cap', 'disk-full'));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind IN ('egress-limit', 'concurrent-bot-cap', 'disk-full')) = (bot_id <> ''));
