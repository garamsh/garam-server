-- A company's data as one sealed file (ADR-0479 decisions 1 and 5 to 8).
--
-- What this adds:
--   org_exports: one row for each file an owner asked for. The row stays
--       when its file is gone. file_key is the key of the try under way
--       or of the file that is ready, sealed under the organization's
--       space key.
--   org_export_pieces: the objects the store holds of a file, each named
--       here before the store may have it. writing_until is when no call
--       that stores it can still be under way.
--   org_export_passed: the things that did not open and were left out,
--       by kind and ID, with no title.
--   org_export_object_deletions: the objects to delete from the store.
--       It names no foreign key, since an organization's objects
--       outlive it.
--
-- What this does to stored rows: nothing, the tables are new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE org_exports (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- An owner when they asked. It names no foreign key, since the row
    -- outlives an account.
    asked_by    text NOT NULL,
    state       text NOT NULL DEFAULT 'preparing'
                CHECK (state IN ('preparing', 'ready', 'failed', 'canceled', 'deleted')),
    asked_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    ready_at    timestamptz,
    ended_at    timestamptz,
    -- The bytes the organization kept when it was asked for, by which
    -- the smallest goes first.
    weight      bigint NOT NULL CHECK (weight >= 0),
    size        bigint CHECK (size >= 0),
    passed      integer NOT NULL DEFAULT 0 CHECK (passed >= 0),
    -- try counts every beginning, and failures those that count toward
    -- the last.
    try         integer NOT NULL DEFAULT 0 CHECK (try >= 0),
    failures    integer NOT NULL DEFAULT 0 CHECK (failures >= 0),
    holder      uuid,
    held_until  timestamptz,
    file_key    bytea,
    key_version integer CHECK (key_version >= 1),
    CONSTRAINT org_exports_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT org_exports_sealed_check CHECK (
        (file_key IS NULL) = (key_version IS NULL)
        AND (file_key IS NULL OR octet_length(file_key) >= 33 AND substring(file_key FOR 5) = '\x01'::bytea || int4send(key_version))),
    CONSTRAINT org_exports_held_check CHECK (
        (holder IS NULL) = (held_until IS NULL) AND (holder IS NULL OR state = 'preparing' AND file_key IS NOT NULL)),
    CONSTRAINT org_exports_ready_check CHECK (
        (ready_at IS NULL) = (state IN ('preparing', 'failed', 'canceled')) AND (size IS NULL) = (ready_at IS NULL)
        AND (state <> 'ready' OR file_key IS NOT NULL)),
    CONSTRAINT org_exports_ended_check CHECK (
        (ended_at IS NULL) = (state IN ('preparing', 'ready')) AND (ended_at IS NULL OR file_key IS NULL))
);
CREATE INDEX org_exports_of_org ON org_exports (org_grn, asked_at DESC);
CREATE UNIQUE INDEX org_exports_one_preparing ON org_exports (org_grn) WHERE state = 'preparing';
CREATE UNIQUE INDEX org_exports_one_ready ON org_exports (org_grn) WHERE state = 'ready';
CREATE INDEX org_exports_open ON org_exports (state) WHERE state IN ('preparing', 'ready');

CREATE TABLE org_export_pieces (
    export_id     uuid NOT NULL REFERENCES org_exports (id) ON DELETE CASCADE,
    number        integer NOT NULL CHECK (number >= 0),
    object_id     uuid NOT NULL UNIQUE,
    writing_until timestamptz,
    PRIMARY KEY (export_id, number)
);

CREATE TABLE org_export_passed (
    export_id uuid NOT NULL REFERENCES org_exports (id) ON DELETE CASCADE,
    kind      text NOT NULL CHECK (kind <> ''),
    item_id   text NOT NULL CHECK (item_id <> ''),
    PRIMARY KEY (export_id, kind, item_id)
);

CREATE TABLE org_export_object_deletions (
    object_id uuid PRIMARY KEY,
    due_from  timestamptz NOT NULL
);
CREATE INDEX org_export_object_deletions_due ON org_export_object_deletions (due_from, object_id);

-- An object that may still be on its way to the store is due once no
-- call that stores it can end after its deletion.
CREATE FUNCTION org_export_pieces_list_deletions() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_export_object_deletions (object_id, due_from)
    SELECT o.object_id, greatest(o.writing_until, clock_timestamp()) FROM old_rows o;
    RETURN NULL;
END
$$;
CREATE TRIGGER org_export_pieces_deleted AFTER DELETE ON org_export_pieces
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION org_export_pieces_list_deletions();

-- Whichever statement ends a file, its key goes with that statement, so
-- nothing opens it from the commit on, and its objects are due.
CREATE FUNCTION org_export_ended() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF OLD.state NOT IN ('preparing', 'ready') THEN
        RAISE EXCEPTION 'org_exports: % has ended', OLD.id;
    END IF;
    NEW.ended_at := clock_timestamp();
    NEW.file_key := NULL;
    NEW.key_version := NULL;
    NEW.holder := NULL;
    NEW.held_until := NULL;
    DELETE FROM org_export_pieces WHERE export_id = OLD.id;
    DELETE FROM org_export_passed WHERE export_id = OLD.id;
    RETURN NEW;
END
$$;
CREATE TRIGGER org_export_ended BEFORE UPDATE OF state ON org_exports
    FOR EACH ROW WHEN (NEW.state IN ('failed', 'canceled', 'deleted'))
    EXECUTE FUNCTION org_export_ended();

-- A file goes at once where who asked for it is no owner any more or is
-- suspended, whichever way that came about.
CREATE FUNCTION org_export_owner_left() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM org_members m
        WHERE m.org_grn = OLD.org_grn AND m.user_grn = OLD.user_grn AND m.role = 'owner' AND m.suspended_at IS NULL) THEN
        RETURN NULL;
    END IF;
    -- In the order in which one that becomes ready takes them.
    PERFORM 1 FROM org_exports WHERE org_grn = OLD.org_grn AND state IN ('preparing', 'ready')
    ORDER BY id FOR NO KEY UPDATE;
    UPDATE org_exports SET state = CASE state WHEN 'preparing' THEN 'canceled' ELSE 'deleted' END
    WHERE org_grn = OLD.org_grn AND asked_by = OLD.user_grn AND state IN ('preparing', 'ready');
    RETURN NULL;
END
$$;
CREATE TRIGGER org_export_owner_left AFTER UPDATE OR DELETE ON org_members
    FOR EACH ROW WHEN (OLD.role = 'owner') EXECUTE FUNCTION org_export_owner_left();
