-- A person's photo (ADR-0457). A row names one object of the blob store:
-- the photo of user_grn, or one waiting to be cleared away, which has
-- none. What this does to stored rows: nothing, the table is new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE user_photos (
    -- The address the photo is read at, drawn at random.
    id         text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
    -- Null before the photo is attached and after it stops being
    -- anyone's: the deletion of the person leaves it so.
    user_grn   text UNIQUE REFERENCES users (grn) ON DELETE SET NULL,
    -- When a row of nobody may be cleared. Null is at once; a row being
    -- stored is given longer than storing takes.
    clear_at   timestamptz
);

-- What the clearing reads.
CREATE INDEX user_photos_of_nobody ON user_photos (clear_at) WHERE user_grn IS NULL;
