-- What was still to be moved of a seat's tasks stays where it is.
SET LOCAL lock_timeout = '5s';
DROP TRIGGER bot_seat_tasks_due ON bot_seats;
DROP FUNCTION bot_seat_tasks_due();
DROP TABLE bot_seat_task_left;
DROP TABLE bot_seat_task_moves;
CREATE OR REPLACE FUNCTION cowork_name(p_grn text)
 RETURNS text
 LANGUAGE sql
 STABLE
AS $function$
    SELECT coalesce(
        (SELECT u.nickname FROM users u WHERE u.grn = p_grn),
        (SELECT b.name FROM registered_bots b WHERE b.grn = p_grn),
        (SELECT b.name FROM bots b WHERE b.grn = p_grn),
        (SELECT d.name FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
         WHERE grn_type(p_grn) = 'bot' AND d.id = grn_id(p_grn) AND d.kind = 'Bot'
           AND grn_id(i.org_grn) = grn_org(p_grn)
           AND bot_is(p_grn, 'declared')
         LIMIT 1), '')
$function$;
