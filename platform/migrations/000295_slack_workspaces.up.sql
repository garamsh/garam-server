-- garam's own Slack app (ADR-0478 decisions 1, 3, 4 and 5).
--
-- What this adds:
--   slack_workspaces: the Slack workspace the one connection of an
--       organization's Slack app is of.
--   slack_people: a member's own account in it.
--   slack_events: each event of Slack's that changed something, for a day,
--       so that one sent again changes nothing.
--
-- The first two go with their connection, in whichever transaction ends
-- it, and a member's row goes as they leave or are suspended.

CREATE TABLE slack_workspaces (
    -- Slack's ID of the workspace.
    team_id      text PRIMARY KEY CHECK (char_length(team_id) BETWEEN 1 AND 64),
    org_grn      text NOT NULL UNIQUE,
    name         text NOT NULL,
    -- The app's own user there.
    bot_user     text NOT NULL CHECK (char_length(bot_user) BETWEEN 1 AND 64),
    -- When the app was last installed there, which an event of an earlier
    -- installation is told by.
    installed_at timestamptz NOT NULL,
    FOREIGN KEY (org_grn, name) REFERENCES connections (org_grn, name) ON DELETE CASCADE
);

CREATE TABLE slack_people (
    team_id    text NOT NULL REFERENCES slack_workspaces (team_id) ON DELETE CASCADE,
    -- Slack's ID of the person.
    slack_user text NOT NULL CHECK (char_length(slack_user) BETWEEN 1 AND 64),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    user_grn   text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    linked_at  timestamptz NOT NULL,
    PRIMARY KEY (team_id, slack_user),
    UNIQUE (org_grn, user_grn)
);
CREATE INDEX slack_people_who ON slack_people (user_grn);

CREATE TABLE slack_events (
    event_id text PRIMARY KEY CHECK (char_length(event_id) BETWEEN 1 AND 128),
    taken_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX slack_events_taken ON slack_events (taken_at);

-- Whichever path ends a membership or suspends it ends the link with it.
CREATE FUNCTION member_is_in_slack_no_more() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM slack_people WHERE org_grn = OLD.org_grn AND user_grn = OLD.user_grn;
    RETURN NULL;
END $$;

CREATE TRIGGER member_is_in_slack_no_more_left AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION member_is_in_slack_no_more();
CREATE TRIGGER member_is_in_slack_no_more_suspended AFTER UPDATE OF suspended_at ON org_members
    FOR EACH ROW WHEN (OLD.suspended_at IS NULL AND NEW.suspended_at IS NOT NULL)
    EXECUTE FUNCTION member_is_in_slack_no_more();

-- The record of changes has each link and its end, whichever path made it.
-- It says whose and never which account of Slack's.
CREATE FUNCTION slack_link_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    r slack_people := coalesce(NEW, OLD);
BEGIN
    INSERT INTO org_changes (org_grn, event, kind, item)
    SELECT r.org_grn, CASE TG_OP WHEN 'INSERT' THEN 'slack_linked' ELSE 'slack_unlinked' END, 'members', r.user_grn
    WHERE EXISTS (SELECT 1 FROM orgs WHERE grn = r.org_grn);
    RETURN NULL;
END $$;

CREATE TRIGGER slack_link_changed AFTER INSERT OR DELETE ON slack_people
    FOR EACH ROW EXECUTE FUNCTION slack_link_changed();
