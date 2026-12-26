-- Drops what was accepted. Going up again starts every bot in a seat
-- with nothing accepted.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER org_skill_acceptances_seat_deleted ON bot_seats;
DROP TRIGGER org_skill_acceptances_left ON bot_seats;
DROP FUNCTION org_skill_acceptances_end();
DROP TABLE org_skill_acceptances;
