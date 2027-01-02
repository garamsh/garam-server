SET LOCAL lock_timeout = '5s';

DROP TRIGGER org_skills_declaration_deleted ON bot_declarations;
DROP TRIGGER org_skills_bot_undeclared ON bot_declarations;
DROP TRIGGER org_skills_seat_deleted ON bot_seats;
DROP TRIGGER org_skills_bot_left ON bot_seats;
DROP FUNCTION org_skills_undeclare();
DROP FUNCTION org_skills_unseat();
ALTER TABLE org_skills DROP COLUMN bots;
