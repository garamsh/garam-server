DROP TRIGGER org_change_of_row ON slack_channels;
DROP TRIGGER org_change_of_row ON slack_channel_bots;
ALTER TABLE slack_channels DROP COLUMN unnamed_bot;
