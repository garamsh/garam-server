DELETE FROM bot_usage_notices WHERE kind = 'concurrent-bot-cap';

ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_bot;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_bot
    CHECK ((kind = 'egress-limit') = (bot_id <> ''));
ALTER TABLE bot_usage_notices DROP CONSTRAINT bot_usage_notices_kind;
ALTER TABLE bot_usage_notices ADD CONSTRAINT bot_usage_notices_kind
    CHECK (kind IN ('warning', 'limit', 'stopped', 'egress-limit'));
