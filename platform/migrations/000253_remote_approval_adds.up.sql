-- The kind of device the listed one of an approval says it is adding, so
-- that a page takes part by itself only where a browser is the one added.
--
-- What this does to stored rows: the column is NULL in every approval
-- there is, which reads as a kind nobody said.
SET LOCAL lock_timeout = '5s';

ALTER TABLE remote_approvals ADD COLUMN adds text CHECK (adds IN ('phone', 'pc', 'browser'));
