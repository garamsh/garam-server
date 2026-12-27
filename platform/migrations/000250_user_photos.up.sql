-- A person's photo (ADR-0457). A row names one object of the blob store:
-- the photo of user_grn, or one waiting to be cleared away, which has
-- none. The object is sealed under a key of its own, kept here sealed
-- under the person's space key (ADR-0385). What this does to stored rows: nothing, the table is new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE user_photos (
    -- The address the photo is read at, drawn at random.
    id         text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
    -- Null before the photo is attached and after it stops being
    -- anyone's: the deletion of the person leaves it so.
    user_grn   text UNIQUE REFERENCES users (grn) ON DELETE SET NULL,
    -- When a row of nobody may be cleared. Null is at once; a row being
    -- stored is given longer than storing takes.
    clear_at   timestamptz,
    -- The object's own key, sealed; the version of the person's space
    -- key it is sealed under; and the bytes of the picture it holds. A
    -- row that was never attached holds none.
    photo_key    bytea,
    key_version  integer,
    size         integer,
    CHECK (user_grn IS NULL
        OR photo_key IS NOT NULL AND key_version >= 1 AND size > 0),
    CONSTRAINT user_photos_space_key_fkey
        FOREIGN KEY (user_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version)
);

-- What the clearing reads.
CREATE INDEX user_photos_of_nobody ON user_photos (clear_at) WHERE user_grn IS NULL;
