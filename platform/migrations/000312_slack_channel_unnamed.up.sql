SET LOCAL lock_timeout = '5s';
-- Which bot of a channel answers a call that names none (ADR-0478
-- decision 7), and the record of who gives a bot a channel.

-- NULL is that none was picked. Where a channel has one bot it is that
-- one, which is not written here. The pick ends with the bot's own row.
ALTER TABLE slack_channels ADD COLUMN unnamed_bot text,
    ADD CONSTRAINT slack_channels_unnamed_bot_fkey FOREIGN KEY (id, unnamed_bot)
        REFERENCES slack_channel_bots (channel_id, bot_grn) ON DELETE SET NULL (unnamed_bot);

-- What is kept of the channel is garam's own ID of it.
CREATE TRIGGER org_change_of_row AFTER INSERT OR DELETE ON slack_channel_bots
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('bot_grn', 'channel_id');
CREATE TRIGGER org_change_of_row AFTER UPDATE OF unnamed_bot ON slack_channels
    FOR EACH ROW WHEN (OLD.unnamed_bot IS DISTINCT FROM NEW.unnamed_bot)
    EXECUTE FUNCTION org_change_of_row('unnamed_bot', 'id');
