-- Tasks, their questions and the Inbox (garam ADR-0377, ADR-0379,
-- ADR-0380; garam-server ADR-0381).
--
-- What this adds:
--   cowork_task_moves, cowork_questions, cowork_answers: what happened to
--       a task, what was asked with it and the one answer to each. What
--       they say is sealed in their column said, under the page's key.
--   cowork_tasks, cowork_task_people: which pages are tasks, when one
--       last moved and when it was done, and one row for each principal a
--       task names. They say neither which property names whom nor the
--       status.
--   cowork_tasks_unread: the pages sealed before this, which only a
--       server can read. The sealing takes those that are tasks into the
--       index and empties it.
--   cowork_task_laters: until when a person put a task off.
--   cowork_notices gains the comment and the copy a notice is of, the bot
--       it is for and when it was read.
--   cowork_shares.page_only: a share of the page itself and nothing under
--       it. A recipient may hold one beside a share of the page and what
--       is under it.
--   cowork_parties: whom an organization's page may name, the bots it
--       placed on a cluster among them.
--
-- What this does to stored rows: no page, share or notice changes. Every
-- plaintext page with an assignee gets the move that gave it to them, by
-- its author at its last change, and its rows of the index. That reads
-- the page's values, so it reaches the pages no server has sealed: this
-- is applied with 000186, before any is. One sealed before it is in
-- cowork_tasks_unread. The wakes of a page that is a task go: a task
-- wakes nobody.

LOCK TABLE cowork_nodes, cowork_shares, cowork_notices, cowork_comments, cowork_copies IN SHARE ROW EXCLUSIVE MODE;

-- What happened to a task, one row a move. said is
-- {"move", "status", "to", "note", "question"}.
CREATE TABLE cowork_task_moves (
    id          uuid PRIMARY KEY,
    node_id     uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    by_grn      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0)
);

CREATE INDEX cowork_task_moves_node_idx ON cowork_task_moves (node_id, seq DESC);

-- A question sent with a task. said is {"text", "buttons"}, and no
-- statement writes it again but a resealing.
CREATE TABLE cowork_questions (
    id           uuid PRIMARY KEY,
    node_id      uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    by_grn       text NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    withdrawn_at timestamptz,
    said         bytea NOT NULL,
    key_version  integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    UNIQUE (node_id, id)
);

CREATE INDEX cowork_questions_node_idx ON cowork_questions (node_id, seq);

-- The answer to a question, one for each. said is {"button", "words"}.
CREATE TABLE cowork_answers (
    node_id     uuid NOT NULL,
    question_id uuid NOT NULL,
    by_grn      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    PRIMARY KEY (node_id, question_id),
    FOREIGN KEY (node_id, question_id) REFERENCES cowork_questions (node_id, id) ON DELETE CASCADE
);

CREATE TABLE cowork_tasks (
    node_id  uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    moved_at timestamptz NOT NULL,
    done_at  timestamptz
);

CREATE TABLE cowork_task_people (
    node_id  uuid NOT NULL REFERENCES cowork_tasks (node_id) ON DELETE CASCADE,
    who_grn  text NOT NULL,
    moved_at timestamptz NOT NULL,
    PRIMARY KEY (node_id, who_grn)
);

CREATE INDEX cowork_task_people_who_idx ON cowork_task_people (who_grn, moved_at DESC);

CREATE TABLE cowork_tasks_unread (
    node_id uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE
);

INSERT INTO cowork_tasks_unread (node_id) SELECT id FROM cowork_nodes WHERE key_version > 0;

CREATE TABLE cowork_task_laters (
    node_id  uuid NOT NULL REFERENCES cowork_tasks (node_id) ON DELETE CASCADE,
    user_grn text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    until    timestamptz NOT NULL,
    PRIMARY KEY (node_id, user_grn)
);

INSERT INTO cowork_task_moves (id, node_id, by_grn, at, said)
SELECT gen_random_uuid(), n.id, n.author_grn, n.changed_at,
       convert_to(jsonb_build_object('move', 'assign', 'status', coalesce(nullif(n.properties ->> 'status', ''), 'planned'),
                                     'to', n.properties ->> 'assignee')::text, 'UTF8')
FROM cowork_nodes n
WHERE n.key_version = 0 AND coalesce(n.properties ->> 'assignee', '') <> '';

INSERT INTO cowork_tasks (node_id, moved_at, done_at)
SELECT n.id, n.changed_at, CASE WHEN n.properties ->> 'status' = 'done' THEN n.changed_at END
FROM cowork_nodes n
WHERE n.key_version = 0 AND coalesce(n.properties ->> 'assignee', '') <> '';

INSERT INTO cowork_task_people (node_id, who_grn, moved_at)
SELECT DISTINCT n.id, who, t.moved_at
FROM cowork_tasks t JOIN cowork_nodes n ON n.id = t.node_id,
     unnest(ARRAY[n.properties ->> 'assignee', n.properties ->> 'accountable', n.author_grn]) AS who
WHERE coalesce(who, '') <> ''
  AND (grn_type(who) IS DISTINCT FROM 'bot' OR who IN (n.properties ->> 'assignee', n.author_grn));

DELETE FROM cowork_wakes w USING cowork_tasks t WHERE t.node_id = w.node_id;

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['cowork_task_moves', 'cowork_questions', 'cowork_answers'] LOOP
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (key_version = 0
            OR octet_length(said) >= 33 AND substring(said FOR 5) = ''\x01''::bytea || int4send(key_version))', t, t || '_sealed_check');
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_insert AFTER INSERT ON %I REFERENCING NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_update AFTER UPDATE ON %I REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_delete AFTER DELETE ON %I REFERENCING OLD TABLE AS old_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
    END LOOP;
END;
$$;

UPDATE cowork_page_bytes b SET bytes = b.bytes + m.n
FROM (SELECT node_id, sum(octet_length(said))::bigint AS n FROM cowork_task_moves GROUP BY node_id) m
WHERE m.node_id = b.node_id;

CREATE INDEX cowork_task_moves_unsealed_idx ON cowork_task_moves (id) WHERE key_version = 0;
CREATE INDEX cowork_questions_unsealed_idx ON cowork_questions (id) WHERE key_version = 0;
CREATE INDEX cowork_answers_unsealed_idx ON cowork_answers (question_id) WHERE key_version = 0;

-- What a change to a page, or a comment on a page or on the copy of a
-- personal page, tells a person or a bot: one for each page and person,
-- the latest, and one for each comment and whoever it tells. A comment
-- alone tells a bot, and is the one thing a copy's notice is of. A
-- newer one takes the place of the one before it, unread, under an ID
-- of its own.
ALTER TABLE cowork_notices
    DROP CONSTRAINT cowork_notices_pkey,
    DROP CONSTRAINT cowork_notices_id_key,
    DROP CONSTRAINT cowork_notices_kind_check,
    ALTER COLUMN node_id DROP NOT NULL,
    ALTER COLUMN user_grn DROP NOT NULL,
    ADD COLUMN copy_id    uuid REFERENCES cowork_copies (id) ON DELETE CASCADE,
    ADD COLUMN comment_id uuid REFERENCES cowork_comments (id) ON DELETE CASCADE,
    ADD COLUMN bot_grn    text,
    ADD COLUMN read_at    timestamptz,
    ADD PRIMARY KEY (id),
    ADD CONSTRAINT cowork_notices_place_check CHECK ((node_id IS NULL) <> (copy_id IS NULL)),
    ADD CONSTRAINT cowork_notices_told_check CHECK ((user_grn IS NULL) <> (bot_grn IS NULL)),
    ADD CONSTRAINT cowork_notices_kind_check CHECK (CASE WHEN comment_id IS NULL
        THEN node_id IS NOT NULL AND user_grn IS NOT NULL AND kind IN ('mentioned', 'assigned', 'review', 'done')
        ELSE kind IN ('mentioned', 'replied') END);

CREATE UNIQUE INDEX cowork_notices_page_key ON cowork_notices (node_id, user_grn) WHERE comment_id IS NULL;
CREATE UNIQUE INDEX cowork_notices_comment_key ON cowork_notices (comment_id, coalesce(user_grn, bot_grn)) WHERE comment_id IS NOT NULL;
CREATE INDEX cowork_notices_bot_idx ON cowork_notices (bot_grn, at DESC) WHERE bot_grn IS NOT NULL;
CREATE INDEX cowork_notices_node_idx ON cowork_notices (node_id) WHERE node_id IS NOT NULL;
CREATE INDEX cowork_notices_copy_idx ON cowork_notices (copy_id) WHERE copy_id IS NOT NULL;

-- Whom an organization's page may name: its members and its bots, each
-- registered one with the member who registered it. A bot the
-- organization runs itself, a record of its own or declared on one of
-- its clusters, has no owner but the organization.
CREATE VIEW cowork_parties AS
    SELECT m.org_grn, u.grn, u.nickname AS name, false AS bot, NULL::text AS owner_grn, m.suspended_at IS NULL AS active
    FROM org_members m JOIN users u ON u.grn = m.user_grn
    UNION ALL
    SELECT b.org_grn, b.grn, b.name, true, b.owner_grn, b.state = 'active' FROM registered_bots b
    UNION ALL
    SELECT b.org_grn, b.grn, coalesce(b.name, ''), true, NULL, true FROM bots b
    UNION ALL
    SELECT i.org_grn, 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id, d.name, true, NULL, true
    FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
    WHERE i.org_grn IS NOT NULL AND d.kind = 'Bot' AND NOT d.tombstoned
      AND NOT EXISTS (SELECT 1 FROM bots b WHERE b.grn = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id);

-- What is shared with a bot is with that bot: once it is deleted or its
-- registration ends nothing is, and one declared again under its name
-- starts with nothing. The lock is the one a list is changed under and
-- is taken before the shares are looked for, so none is left behind by a
-- share made meanwhile. A bot's end takes it before any row, as a
-- member's does (LockPages in internal/org).
CREATE FUNCTION cowork_shares_end_with_bot() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_bot text;
    v_org text;
BEGIN
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        SELECT i.org_grn, 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || OLD.id INTO v_org, v_bot
        FROM instances i WHERE i.grn = OLD.instance_grn AND i.org_grn IS NOT NULL;
    ELSE
        v_org := OLD.org_grn;
        v_bot := OLD.grn;
    END IF;
    IF v_bot IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(v_org, 0));
    DELETE FROM cowork_shares s
    WHERE s.recipient_grn = v_bot
      AND NOT EXISTS (SELECT 1 FROM cowork_parties a WHERE a.org_grn = v_org AND a.grn = v_bot AND a.active);
    RETURN NULL;
END
$$;

-- The bots declared on an instance go with it, by a cascade that finds
-- no instance to read their organization from, so this is done before.
CREATE FUNCTION cowork_shares_end_with_instance() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));
    DELETE FROM cowork_shares s USING bot_declarations d
    WHERE d.instance_grn = OLD.grn AND d.kind = 'Bot'
      AND s.recipient_grn = 'grn:' || grn_id(OLD.org_grn) || '/iam/bot/' || d.id
      AND NOT EXISTS (SELECT 1 FROM bots b WHERE b.grn = s.recipient_grn);
    RETURN OLD;
END
$$;

CREATE TRIGGER cowork_shares_end_with_instance BEFORE DELETE ON instances
    FOR EACH ROW WHEN (OLD.org_grn IS NOT NULL) EXECUTE FUNCTION cowork_shares_end_with_instance();
CREATE TRIGGER cowork_shares_end_with_declaration AFTER UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW WHEN (NEW.kind = 'Bot' AND NEW.tombstoned AND NOT OLD.tombstoned) EXECUTE FUNCTION cowork_shares_end_with_bot();
CREATE TRIGGER cowork_shares_end_with_deleted_declaration AFTER DELETE ON bot_declarations
    FOR EACH ROW WHEN (OLD.kind = 'Bot') EXECUTE FUNCTION cowork_shares_end_with_bot();
CREATE TRIGGER cowork_shares_end_with_bot AFTER DELETE ON bots
    FOR EACH ROW EXECUTE FUNCTION cowork_shares_end_with_bot();
CREATE TRIGGER cowork_shares_end_with_registration AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW WHEN (NEW.state = 'ended' AND OLD.state <> 'ended') EXECUTE FUNCTION cowork_shares_end_with_bot();
CREATE TRIGGER cowork_shares_end_with_deleted_registration AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION cowork_shares_end_with_bot();

-- The nickname or the name of whoever a page or a change to one names,
-- and '' where it is no longer kept.
CREATE FUNCTION cowork_name(p_grn text) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT coalesce(
        (SELECT u.nickname FROM users u WHERE u.grn = p_grn),
        (SELECT b.name FROM registered_bots b WHERE b.grn = p_grn),
        (SELECT b.name FROM bots b WHERE b.grn = p_grn),
        (SELECT d.name FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
         WHERE grn_type(p_grn) = 'bot' AND d.id = grn_id(p_grn) AND d.kind = 'Bot'
           AND grn_id(i.org_grn) = grn_org(p_grn)
         LIMIT 1), '')
$$;

ALTER TABLE cowork_shares
    ADD COLUMN page_only boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT cowork_shares_node_id_recipient_grn_key,
    ADD CONSTRAINT cowork_shares_node_recipient_key UNIQUE (node_id, recipient_grn, page_only),
    ADD CONSTRAINT cowork_shares_page_only_check CHECK (NOT page_only OR node_id IS NOT NULL AND role <> 'manage');

-- The policy service reads a page-only share as it reads a share, by a
-- mark of its own, `page <page GRN> <principal GRN>`. On a page shared
-- only to those listed, whom it names is in a listing apart from the
-- page's own, grn:<org>/iam/listing/<page id>-page-<role>, which the
-- page's forbid lets through on the page itself alone. Neither list of a
-- page above nor who manages it counts one.
CREATE OR REPLACE FUNCTION cowork_document_id(p_id text) RETURNS uuid
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE WHEN split_part(p_id, '/', 4) ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(-(page-)?(view|comment|edit|manage))?$'
                THEN left(split_part(p_id, '/', 4), 36)::uuid END
$$;

CREATE OR REPLACE FUNCTION cowork_list_rank(p_node uuid, p_user text) RETURNS integer
LANGUAGE sql STABLE AS $$
    SELECT coalesce(max(cowork_role_rank(s.role)), 0) FROM cowork_shares s
    WHERE s.node_id = p_node AND NOT s.page_only
      AND (s.recipient_grn = p_user
           OR s.recipient_grn IN (SELECT m.group_grn FROM group_members m WHERE m.member_grn = p_user))
$$;

CREATE OR REPLACE FUNCTION cowork_reach(p_node uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.listed_only, 1 AS depth FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.listed_only, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT md5(coalesce(string_agg(up.id || ' ' || up.listed_only || ' ' || coalesce((
        SELECT string_agg(s.recipient_grn || ' ' || s.role || CASE WHEN s.page_only THEN ' page' ELSE '' END, ' '
                          ORDER BY s.recipient_grn, s.page_only)
        FROM cowork_shares s WHERE s.node_id = up.id), ''), '|' ORDER BY up.depth), ''))
    FROM up
$$;

CREATE OR REPLACE FUNCTION policy_document_share_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT s.role FROM cowork_shares s
        JOIN cowork_nodes n ON n.id = s.node_id
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
      AND s.recipient_grn = split_part(p_id, ' ', 3)
      AND s.page_only = (split_part(p_id, ' ', 1) = 'page')
$$;

CREATE OR REPLACE FUNCTION policy_entity_state(p_type text, p_id text)
 RETURNS TABLE(org text, members text, parent_types text[], parent_ids text[], operations text[])
 LANGUAGE sql
 STABLE
AS $function$
    WITH self AS (
        SELECT grn AS org, grn AS members FROM orgs
            WHERE p_type = 'Iam::Org' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM orgs
            WHERE p_type = 'Iam::OrgMembers' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM groups
            WHERE p_type = 'Iam::Team' AND grn = p_id
        UNION ALL
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_document_grn(n.org_grn, n.id)
              AND NOT policy_document_shut(n.id)
        UNION ALL
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Listing' AND n.listed_only AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_listing_grn(n.org_grn, n.id, substr(split_part(p_id, '/', 4), 38))
        UNION ALL
        SELECT org_grn, NULL FROM projects
            WHERE p_type = 'Iam::Project' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM users
            WHERE p_type = 'Iam::User' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM operators
            WHERE p_type = 'Iam::Operator' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM installations
            WHERE p_type = 'Iam::Installation' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM instances
            WHERE p_type = 'Iam::Instance' AND grn = p_id
        UNION ALL
        SELECT i.org_grn, NULL FROM bot_declarations d
            JOIN instances i ON i.grn = d.instance_grn
            WHERE p_type = 'Iam::Bot' AND d.id = split_part(p_id, '/', 4)
              AND p_id = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
              AND d.kind = 'Bot' AND NOT d.tombstoned
        UNION ALL
        SELECT org_grn, NULL FROM registered_bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id
    ), held (op) AS (
        SELECT o FROM operator_delegations d, unnest(d.operations) AS o
        WHERE p_type = 'Iam::Operator' AND d.operator_grn = p_id
          AND d.ended_at IS NULL
        UNION ALL
        SELECT f FROM installations n
            JOIN apps a ON a.grn = n.app_grn, unnest(a.fixed_policies) AS f
        WHERE p_type = 'Iam::Installation' AND n.grn = p_id
          AND n.revoked_at IS NULL
    ), parents (ptype, pid) AS (
        SELECT 'Iam::Org', s.org FROM self s
            WHERE p_type IN ('Iam::Team', 'Iam::Project', 'Iam::Bot', 'Iam::Operator',
                             'Iam::Installation', 'Iam::Listing')
        UNION ALL
        SELECT 'Iam::Org', n.org_grn FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND n.parent_id IS NULL
        UNION ALL
        SELECT 'Iam::Document', cowork_document_grn(q.org_grn, q.id) FROM cowork_nodes n
            JOIN cowork_nodes q ON q.id = n.parent_id
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
        UNION ALL
        SELECT 'Iam::Listing', cowork_listing_grn(n.org_grn, n.id, CASE WHEN s.page_only THEN 'page-' ELSE '' END || s.role) FROM cowork_shares s
            JOIN cowork_nodes n ON n.id = s.node_id
            WHERE p_type IN ('Iam::User', 'Iam::Bot', 'Iam::Team')
              AND s.recipient_grn = p_id AND n.listed_only
        UNION ALL
        SELECT 'Iam::OrgMembers', s.org FROM self s
            WHERE p_type IN ('Iam::Bot', 'Iam::Operator', 'Iam::Installation')
              AND NOT principal_suspended(s.org, p_id)
        UNION ALL
        SELECT 'Iam::Installation', i.installation_grn FROM instances i
            WHERE p_type = 'Iam::Instance' AND i.grn = p_id
        UNION ALL
        SELECT 'Iam::OrgMembers', m.org_grn FROM org_members m
            WHERE p_type = 'Iam::User' AND m.user_grn = p_id
              AND m.suspended_at IS NULL
        UNION ALL
        SELECT 'Iam::Team', m.group_grn FROM group_members m
            JOIN groups g ON g.grn = m.group_grn
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
              AND NOT principal_suspended(g.org_grn, p_id)
              AND NOT EXISTS (
                  SELECT 1 FROM registered_bots r
                  WHERE r.grn = p_id
                    AND NOT EXISTS (
                        SELECT 1 FROM group_members o
                        WHERE o.group_grn = m.group_grn
                          AND o.member_grn = r.owner_grn))
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            JOIN projects pr ON pr.grn = m.project_grn
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
              AND NOT principal_suspended(pr.org_grn, p_id)
              AND NOT EXISTS (
                  SELECT 1 FROM registered_bots r
                  WHERE r.grn = p_id
                    AND NOT EXISTS (
                        SELECT 1 FROM project_members o
                        WHERE o.project_grn = m.project_grn
                          AND o.member_grn = r.owner_grn))
    )
    SELECT s.org, s.members,
           COALESCE(array_agg(p.ptype ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           COALESCE(array_agg(p.pid ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C")
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$function$;

CREATE OR REPLACE FUNCTION policy_outbox_track_cowork_node() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row cowork_nodes%ROWTYPE;
    v_home boolean;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Document', cowork_document_grn(v_row.org_grn, v_row.id));
    -- What is under a page that comes from under a refused restriction, or
    -- goes under one, is fed again or taken out with it.
    IF TG_OP = 'UPDATE' AND NEW.parent_id IS DISTINCT FROM OLD.parent_id
       AND (policy_document_shut(OLD.parent_id) OR policy_document_shut(NEW.id)) THEN
        PERFORM policy_outbox_mark_subtree(NEW.id);
    END IF;
    v_home := v_row.parent_id IS NOT NULL
        AND EXISTS (SELECT 1 FROM cowork_nodes m WHERE m.id = v_row.parent_id AND m.reserved = 'memory');
    IF TG_OP <> 'INSERT' OR v_row.listed_only OR v_home THEN
        PERFORM policy_outbox_mark('Iam::DocumentAccess',
            'restrict ' || cowork_document_grn(v_row.org_grn, v_row.id));
    END IF;
    IF v_row.listed_only OR (TG_OP = 'UPDATE' AND OLD.listed_only) THEN
        PERFORM policy_outbox_mark('Iam::Listing', cowork_listing_grn(v_row.org_grn, v_row.id, role))
        FROM unnest(ARRAY['view', 'comment', 'edit', 'manage', 'page-view', 'page-comment', 'page-edit']) AS role;
        PERFORM policy_outbox_mark(CASE split_part(s.recipient_grn, '/', 3)
                                       WHEN 'user' THEN 'Iam::User'
                                       WHEN 'bot' THEN 'Iam::Bot'
                                       ELSE 'Iam::Team' END, s.recipient_grn)
        FROM cowork_shares s WHERE s.node_id = v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_cowork_share() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row cowork_shares%ROWTYPE;
    v_org text;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    IF v_row.node_id IS NULL THEN
        RETURN NULL;
    END IF;
    SELECT org_grn INTO v_org FROM cowork_nodes WHERE id = v_row.node_id;
    IF v_org IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::DocumentAccess',
        CASE WHEN v_row.page_only THEN 'page ' ELSE 'share ' END || cowork_document_grn(v_org, v_row.node_id) || ' ' || v_row.recipient_grn);
    PERFORM policy_outbox_mark(CASE split_part(v_row.recipient_grn, '/', 3)
                                   WHEN 'user' THEN 'Iam::User'
                                   WHEN 'bot' THEN 'Iam::Bot'
                                   ELSE 'Iam::Team' END, v_row.recipient_grn);
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION cowork_keep_a_manager() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_theirs uuid[];
    v_page record;
    v_who text;
BEGIN
    -- What moves, restricts or lists the organization's pages takes the
    -- same lock, so two that leave together, or one that leaves while a
    -- list changes, each see what the other left.
    PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));

    v_theirs := ARRAY(
        SELECT n.id FROM cowork_nodes n
        WHERE n.org_grn = OLD.org_grn AND n.listed_only
          AND cowork_list_rank(n.id, OLD.user_grn) = cowork_role_rank('manage'));

    DELETE FROM cowork_shares s USING cowork_nodes n
    WHERE n.id = s.node_id AND n.org_grn = OLD.org_grn AND s.recipient_grn = OLD.user_grn;

    -- From the top down, so the page above has its manager by the time one
    -- is looked for under it.
    FOR v_page IN
        WITH RECURSIVE tree AS (
            SELECT n.id, n.listed_only, NULL::uuid AS above, 1 AS depth
            FROM cowork_nodes n WHERE n.org_grn = OLD.org_grn AND n.parent_id IS NULL
            UNION ALL
            SELECT n.id, n.listed_only, CASE WHEN t.listed_only THEN t.id ELSE t.above END, t.depth + 1
            FROM tree t JOIN cowork_nodes n ON n.parent_id = t.id
        )
        SELECT id, above FROM tree WHERE id = ANY(v_theirs) ORDER BY depth, id
    LOOP
        CONTINUE WHEN EXISTS (
            SELECT 1 FROM org_members m
            WHERE m.org_grn = OLD.org_grn AND cowork_list_rank(v_page.id, m.user_grn) = cowork_role_rank('manage'));
        SELECT m.user_grn INTO v_who FROM org_members m
        WHERE m.org_grn = OLD.org_grn
          AND CASE WHEN v_page.above IS NULL THEN m.role = 'owner'
                   ELSE m.user_grn IN (SELECT c.user_grn FROM cowork_managers(v_page.above) c) END
        ORDER BY m.suspended_at IS NOT NULL, m.created_at, m.user_grn
        LIMIT 1;
        IF v_who IS NULL THEN
            SELECT s.recipient_grn INTO v_who FROM cowork_shares s
            WHERE s.node_id = v_page.above AND s.role = 'manage'
            ORDER BY s.shared_at, s.recipient_grn
            LIMIT 1;
        END IF;
        CONTINUE WHEN v_who IS NULL;
        INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by)
        VALUES (v_page.id, v_who, 'manage', OLD.org_grn)
        ON CONFLICT (node_id, recipient_grn, page_only) DO UPDATE SET role = 'manage';
    END LOOP;
    RETURN NULL;
END
$$;

-- Where the feed is on, a page shared only to those listed has its
-- forbid written anew, and the listings of whom it alone is given to.
DO $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN;
    END IF;
    PERFORM policy_outbox_mark('Iam::DocumentAccess', 'restrict ' || cowork_document_grn(n.org_grn, n.id))
    FROM cowork_nodes n WHERE n.listed_only;
    PERFORM policy_outbox_mark('Iam::Listing', cowork_listing_grn(n.org_grn, n.id, role))
    FROM cowork_nodes n, unnest(ARRAY['page-view', 'page-comment', 'page-edit']) AS role WHERE n.listed_only;
END
$$;
