SET LOCAL lock_timeout = '5s';

-- A rename's record keeps the name the policy had and the one it was
-- given, which cannot be read back once the next rename lands. Rows
-- already stored hold neither.
ALTER TABLE audit_records
    ADD COLUMN name_from text,
    ADD COLUMN name_to text;

-- NOT VALID leaves the stored rows unread while the table is locked;
-- every one of them holds two nulls, which the constraint allows.
ALTER TABLE audit_records ADD CONSTRAINT audit_records_names CHECK (
    (name_from IS NULL) = (name_to IS NULL)
    AND (name_from IS NULL
         OR (kind = 'write' AND outcome IS NOT DISTINCT FROM 'renamed'
             AND char_length(name_from) <= 100
             AND char_length(name_to) <= 100))
) NOT VALID;
