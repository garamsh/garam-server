ALTER TABLE registered_bots DROP COLUMN look;
ALTER TABLE users DROP CONSTRAINT users_cowork_menus_size;
DROP TRIGGER cowork_menu_of_member ON org_members;
DROP FUNCTION cowork_menu_of_member_clear();
