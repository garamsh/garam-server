DELETE FROM bot_usage_notices WHERE kind = 'disk-full';

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind IN ('egress-limit', 'concurrent-bot-cap')) = (bot_id <> ''));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit', 'concurrent-bot-cap'));
