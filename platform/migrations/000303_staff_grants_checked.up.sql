-- Reads the rows that migration 000302 left unread, beside what is
-- written meanwhile.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_company_check;
