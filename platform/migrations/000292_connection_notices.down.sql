DROP TRIGGER inbox_rows_of_nobody_answering_ended ON bot_answerers;
DROP FUNCTION inbox_rows_of_nobody_answering_ended();
DROP INDEX inbox_rows_nobody_answers;
DROP TRIGGER connections_of_member_left ON org_members;
DROP FUNCTION connections_of_member_left();
DELETE FROM inbox_rows WHERE notice IN ('connector_left', 'nobody_answers');
