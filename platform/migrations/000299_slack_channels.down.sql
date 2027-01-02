SET LOCAL lock_timeout = '5s';
DROP TRIGGER slack_channels_of_declaration_gone ON bot_declarations;
DROP TRIGGER slack_channels_of_declaration_deleted ON bot_declarations;
DROP TRIGGER slack_channels_of_registration_ended ON registered_bots;
DROP TRIGGER slack_channels_of_registration_deleted ON registered_bots;
DROP TRIGGER slack_channels_of_bot_deleted ON bots;
DROP FUNCTION slack_channels_of_bot_gone();
DROP INDEX slack_people_roomed;
ALTER TABLE slack_people
    DROP CONSTRAINT slack_people_rooms_check,
    DROP COLUMN rooms,
    DROP COLUMN rooms_at;
DROP TABLE slack_pictures;
DROP TABLE slack_channel_bots;
DROP TABLE slack_channels;
