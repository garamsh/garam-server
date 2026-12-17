DROP TABLE store_files;
DROP INDEX products_kind_idx;
ALTER TABLE products DROP COLUMN duration_hours, DROP COLUMN kind;
