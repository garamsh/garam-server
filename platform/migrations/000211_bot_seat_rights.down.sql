-- Every seat's list, what was confirmed, and the mail that waits at a
-- seat are lost, and so is what garam wrote in a seat's name. A role
-- that was confirmed and not yet told to the policy service is not
-- given.
SET LOCAL lock_timeout = '5s';
DROP TRIGGER bot_seat_mail_clear ON bot_seat_moves;
DROP TRIGGER bot_seat_mail_undelivered ON bot_seats;
DROP TRIGGER bot_seat_mail_give ON bot_seats;
DROP TRIGGER bot_seat_rights_keep ON registered_bots;
DROP TRIGGER bot_seat_rights_keep_deleted ON registered_bots;
DROP FUNCTION bot_seat_mail_clear();
DROP FUNCTION bot_seat_mail_undelivered();
DROP FUNCTION bot_seat_mail_give();
DROP FUNCTION bot_seat_rights_keep();
DELETE FROM registered_bot_mail WHERE bot_grn LIKE 'grn:%/iam/seat/%' OR from_bot_grn LIKE 'grn:%/iam/seat/%';
CREATE OR REPLACE FUNCTION bot_mail_org(bot text) RETURNS text
LANGUAGE sql STABLE STRICT AS $$
    SELECT b.org_grn FROM registered_bots b WHERE b.grn = bot AND b.state = 'active'
    UNION ALL
    SELECT p.org_grn FROM placed_bots p
    WHERE grn_type(bot) = 'bot' AND p.id = grn_id(bot) AND p.grn = bot
    LIMIT 1
$$;
DROP TABLE bot_seat_mail;
ALTER TABLE bot_seats DROP COLUMN unread_bot;
DROP TABLE bot_seat_roles;
DROP TABLE bot_seat_request_rights;
DROP TABLE bot_seat_rights;
