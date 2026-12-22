SET LOCAL lock_timeout = '5s';

DROP TRIGGER cowork_errands_end_with_member ON org_members;
DROP TRIGGER cowork_errands_end_with_suspension ON org_members;
DROP TRIGGER cowork_errands_end_with_bot ON personal_bots;
DROP TRIGGER cowork_errands_end_with_switch ON personal_bots;
DROP TRIGGER cowork_errands_end_with_page ON cowork_nodes;
DROP TRIGGER cowork_errands_end_with_trash ON cowork_nodes;
DROP FUNCTION cowork_errands_of_member_end();
DROP FUNCTION cowork_errands_of_bot_end();
DROP FUNCTION cowork_errands_of_page_end();
DROP TABLE cowork_errand_events;
DROP TABLE cowork_errands;
DROP FUNCTION cowork_errand_recorded();
ALTER TABLE orgs DROP COLUMN errands;
