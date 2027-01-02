SET LOCAL lock_timeout = '5s';

ALTER TABLE inbox_rows DROP COLUMN limit_until;
