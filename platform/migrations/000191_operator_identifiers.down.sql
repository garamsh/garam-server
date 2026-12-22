SET LOCAL lock_timeout = '5s';
LOCK TABLE operators IN SHARE ROW EXCLUSIVE MODE;

DROP TRIGGER operators_operator_identifier ON operators;
DROP FUNCTION operator_identifier_held();
DROP TABLE operator_identifiers;
