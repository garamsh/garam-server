SET LOCAL lock_timeout = '5s';
DROP TRIGGER member_is_in_slack_no_more_suspended ON org_members;
DROP TRIGGER member_is_in_slack_no_more_left ON org_members;
DROP FUNCTION member_is_in_slack_no_more();
DROP TABLE slack_events;
DROP TABLE slack_link_tries;
DROP TABLE slack_people;
DROP FUNCTION slack_link_changed();
DROP TABLE slack_workspaces;
