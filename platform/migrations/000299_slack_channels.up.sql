SET LOCAL lock_timeout = '5s';
-- The channels of garam's Slack app (ADR-0478 decisions 7, 10 to 12, 14
-- and 15).
--
-- What this adds:
--   slack_channels: garam's own ID of a channel of a connected workspace,
--       for a minute what Slack answered of it, and when the next post may
--       go to it.
--   slack_channel_bots: the bots a channel was given to.
--   slack_pictures: the address of each look a bot has posted with.
--   slack_people.rooms: the private channels a linked member is in, for a
--       minute.
--
-- All of it goes with the workspace, and a bot's row with the bot. A
-- private channel's name is in none of them.

CREATE TABLE slack_channels (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id       text NOT NULL REFERENCES slack_workspaces (team_id) ON DELETE CASCADE,
    -- Slack's ID of the channel.
    channel       text NOT NULL CHECK (char_length(channel) BETWEEN 1 AND 64),
    -- What Slack answered, all NULL where it was not asked. other_company
    -- is that one is in the channel or was asked to be.
    private       boolean,
    other_company boolean,
    app_in        boolean,
    name          text,
    read_at       timestamptz,
    next_post_at  timestamptz,
    UNIQUE (team_id, channel),
    CHECK (num_nulls(private, other_company, app_in, read_at) IN (0, 4)),
    CHECK (name IS NULL OR NOT private AND private IS NOT NULL)
);

CREATE TABLE slack_channel_bots (
    channel_id         uuid NOT NULL REFERENCES slack_channels (id) ON DELETE CASCADE,
    bot_grn            text NOT NULL,
    outside_when_given boolean NOT NULL,
    given_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, bot_grn)
);
CREATE INDEX slack_channel_bots_of_bot ON slack_channel_bots (bot_grn);

CREATE TABLE slack_pictures (
    -- 128 random bits, which are all that the address says.
    id      bytea PRIMARY KEY CHECK (octet_length(id) = 16),
    team_id text NOT NULL REFERENCES slack_workspaces (team_id) ON DELETE CASCADE,
    look    jsonb NOT NULL CHECK (jsonb_typeof(look) = 'object'),
    UNIQUE (team_id, look)
);

ALTER TABLE slack_people
    ADD COLUMN rooms text[],
    ADD COLUMN rooms_at timestamptz,
    ADD CONSTRAINT slack_people_rooms_check CHECK ((rooms IS NULL) = (rooms_at IS NULL));
CREATE INDEX slack_people_roomed ON slack_people (rooms_at) WHERE rooms_at IS NOT NULL;
CREATE INDEX slack_channels_read ON slack_channels (read_at) WHERE read_at IS NOT NULL;

-- A bot that is gone has no channel: its record is deleted, its
-- registration ended, or its declaration is gone or a tombstone.
CREATE FUNCTION slack_channels_of_bot_gone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM slack_channel_bots WHERE bot_grn = CASE TG_TABLE_NAME
        WHEN 'bot_declarations' THEN 'grn:' || grn_org(to_jsonb(OLD) ->> 'instance_grn') || '/iam/bot/' || (to_jsonb(OLD) ->> 'id')
        ELSE to_jsonb(OLD) ->> 'grn' END;
    RETURN NULL;
END $$;

CREATE TRIGGER slack_channels_of_bot_deleted AFTER DELETE ON bots
    FOR EACH ROW EXECUTE FUNCTION slack_channels_of_bot_gone();
CREATE TRIGGER slack_channels_of_registration_deleted AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION slack_channels_of_bot_gone();
CREATE TRIGGER slack_channels_of_registration_ended AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW WHEN (OLD.state = 'active' AND NEW.state <> 'active') EXECUTE FUNCTION slack_channels_of_bot_gone();
CREATE TRIGGER slack_channels_of_declaration_deleted AFTER DELETE ON bot_declarations
    FOR EACH ROW WHEN (OLD.kind = 'Bot') EXECUTE FUNCTION slack_channels_of_bot_gone();
CREATE TRIGGER slack_channels_of_declaration_gone AFTER UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW WHEN (NEW.kind = 'Bot' AND NEW.tombstoned) EXECUTE FUNCTION slack_channels_of_bot_gone();
