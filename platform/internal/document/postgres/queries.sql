-- name: ListFolders :many
SELECT f.id, f.name, (SELECT count(*) FROM org_documents d WHERE d.folder_id = f.id)::bigint AS documents
FROM org_document_folders f
WHERE f.org_grn = @org_grn
ORDER BY f.name;

-- name: CountTopDocuments :one
SELECT count(*)::bigint FROM org_documents WHERE org_grn = @org_grn AND folder_id IS NULL;

-- name: InsertFolder :one
INSERT INTO org_document_folders (org_grn, name, created_by)
VALUES (@org_grn, @name, @created_by)
RETURNING id, name;

-- name: FolderInOrg :one
SELECT EXISTS (SELECT 1 FROM org_document_folders WHERE org_grn = @org_grn AND id = @id)::boolean AS found;

-- name: ListDocuments :many
-- A page of the summaries, the latest change first, one more than a page
-- long so the store can tell whether another page exists. scope is all,
-- top or folder; the cursor is the changed_at and id of the last row of
-- the page before, null for the first.
SELECT d.id, d.folder_id, d.title, d.description, d.format, d.access, d.author_grn, d.editor_grn,
       d.version, d.created_at, d.changed_at
FROM org_documents d
WHERE d.org_grn = @org_grn
  AND (@scope::text = 'all'
       OR (@scope::text = 'top' AND d.folder_id IS NULL)
       OR (@scope::text = 'folder' AND d.folder_id = sqlc.narg('folder_id')))
  AND (sqlc.narg('after_changed')::timestamptz IS NULL
       OR (d.changed_at, d.id) < (sqlc.narg('after_changed')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY d.changed_at DESC, d.id DESC
LIMIT @max;

-- name: GetDocument :one
SELECT id, folder_id, title, description, format, content, access, author_grn, editor_grn, version, created_at, changed_at
FROM org_documents WHERE org_grn = @org_grn AND id = @id;

-- name: LockDocument :one
SELECT id, folder_id, title, description, format, content, access, author_grn, editor_grn, version, created_at, changed_at
FROM org_documents WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: InsertDocument :one
INSERT INTO org_documents (org_grn, folder_id, title, description, format, content, access, author_grn, editor_grn)
VALUES (@org_grn, sqlc.narg('folder_id'), @title, @description, @format, @content, @access, @author_grn, @author_grn)
RETURNING id, created_at, changed_at;

-- name: InsertVersion :exec
INSERT INTO org_document_versions (document_id, version, content, kind, editor_grn)
VALUES (@document_id, @version, @content, @kind, @editor_grn);

-- name: VersionContent :one
SELECT content FROM org_document_versions WHERE document_id = @document_id AND version = @version;

-- name: UpdateDocument :one
UPDATE org_documents
SET title = @title, description = @description, content = @content, access = @access,
    folder_id = sqlc.narg('folder_id'), editor_grn = @editor_grn, version = @version, changed_at = now()
WHERE org_grn = @org_grn AND id = @id
RETURNING changed_at;

-- name: MoveOwnDocuments :execrows
-- The documents the author made that are not in the folder yet, filed
-- there; a null folder is the top.
UPDATE org_documents
SET folder_id = sqlc.narg('folder_id')
WHERE org_grn = @org_grn AND author_grn = @author_grn
  AND folder_id IS DISTINCT FROM sqlc.narg('folder_id');

-- Cowork nodes (ADR-0287). A node's size is the bytes its row keeps:
-- body, properties, drawer and file, each written as it is stored.

-- name: EnsureReservedNodes :exec
-- The trash and the bots' memory, made with the first node an
-- organization writes and kept from then on.
INSERT INTO cowork_nodes (org_grn, path, parent, name, type, reserved, drawer, author_grn, editor_grn, size)
SELECT @org_grn, r.path, '', r.path, 'drawer', r.reserved, d.drawer, 'garam', 'garam', octet_length(d.drawer::text)
FROM (VALUES ('.trash', 'trash'), ('.memory', 'memory')) AS r (path, reserved), (SELECT @drawer::jsonb AS drawer) AS d
ON CONFLICT (org_grn, path) DO NOTHING;

-- name: ListNodeChildren :many
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE n.org_grn = @org_grn AND n.parent = @parent AND n.name > @after
ORDER BY n.name
LIMIT @max;

-- name: GetNode :one
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, n.body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE n.org_grn = @org_grn AND n.id = @id;

-- name: LockNode :one
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, n.body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce((SELECT f.media_type FROM cowork_files f WHERE f.node_id = n.id), '')::text AS media_type,
       coalesce((SELECT octet_length(f.data) FROM cowork_files f WHERE f.node_id = n.id), 0)::integer AS file_bytes
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.id = @id
FOR UPDATE OF n;

-- name: LockNodeAtPath :one
-- The drawer a node is written into, held so that it is neither moved
-- nor its fields changed while the write lasts.
SELECT id, type, drawer FROM cowork_nodes WHERE org_grn = @org_grn AND path = @path FOR UPDATE;

-- name: PathTaken :one
SELECT EXISTS (SELECT 1 FROM cowork_nodes WHERE org_grn = @org_grn AND path = @path)::boolean AS taken;

-- name: DrawerDepthUnder :one
-- How many names the deepest drawer under the path has, 0 where none is.
SELECT coalesce(max(array_length(string_to_array(path, '/'), 1)), 0)::integer AS depth
FROM cowork_nodes
WHERE org_grn = @org_grn AND type = 'drawer' AND starts_with(path, @path::text || '/');

-- name: InsertNode :one
INSERT INTO cowork_nodes (org_grn, path, parent, name, type, body, properties, drawer, schedule, todo, author_grn, editor_grn, size)
VALUES (@org_grn, @path, @parent, @name, @type, @body, @properties, sqlc.narg('drawer'), sqlc.narg('schedule'), sqlc.narg('todo'),
        @author_grn, @author_grn, 0)
RETURNING id, created_at, changed_at;

-- name: RefreshNodeSize :one
-- A node's size, read off what its row and its file keep.
UPDATE cowork_nodes
SET size = octet_length(body) + octet_length(properties::text) + coalesce(octet_length(drawer::text), 0)
         + coalesce(octet_length(schedule::text), 0) + coalesce(octet_length(todo::text), 0)
         + coalesce((SELECT octet_length(f.data) FROM cowork_files f WHERE f.node_id = cowork_nodes.id), 0)
WHERE id = @id
RETURNING size;

-- name: InsertNodeVersion :exec
INSERT INTO cowork_node_versions (node_id, version, kind, path, body, properties, drawer, schedule, todo, editor_grn, size)
SELECT n.id, n.version, @kind, n.path, n.body, n.properties, n.drawer, n.schedule, n.todo, @editor_grn,
       octet_length(n.body) + octet_length(n.properties::text) + coalesce(octet_length(n.drawer::text), 0)
       + coalesce(octet_length(n.schedule::text), 0) + coalesce(octet_length(n.todo::text), 0)
FROM cowork_nodes n WHERE n.id = @node_id;

-- name: NodeVersionBody :one
SELECT body FROM cowork_node_versions WHERE node_id = @node_id AND version = @version;

-- name: UpdateNode :one
UPDATE cowork_nodes
SET body = @body, properties = @properties, drawer = sqlc.narg('drawer'), schedule = sqlc.narg('schedule'),
    todo = sqlc.narg('todo'), editor_grn = @editor_grn, version = @version, changed_at = now()
WHERE org_grn = @org_grn AND id = @id
RETURNING changed_at;

-- name: ChildProperties :many
SELECT id, properties FROM cowork_nodes WHERE org_grn = @org_grn AND parent = @parent ORDER BY name FOR UPDATE;

-- name: SetNodeProperties :exec
UPDATE cowork_nodes
SET properties = @properties WHERE id = @id;

-- name: MoveSubtree :execrows
-- The node at old_path takes new_path, new_parent and new_name, and
-- everything under it follows. Every SET reads the row as it was.
UPDATE cowork_nodes
SET path = @new_path::text || substr(path, char_length(@old_path::text) + 1),
    parent = CASE WHEN path = @old_path::text THEN @new_parent::text
                  ELSE @new_path::text || substr(parent, char_length(@old_path::text) + 1) END,
    name = CASE WHEN path = @old_path::text THEN @new_name::text ELSE name END
WHERE org_grn = @org_grn AND (path = @old_path::text OR starts_with(path, @old_path::text || '/'));

-- name: MarkMoved :exec
UPDATE cowork_nodes
SET trashed_from = sqlc.narg('trashed_from'), properties = @properties, editor_grn = @editor_grn,
    version = version + 1, changed_at = now()
WHERE org_grn = @org_grn AND id = @id;

-- name: DeleteSubtree :execrows
DELETE FROM cowork_nodes
WHERE org_grn = @org_grn AND (path = @path::text OR starts_with(path, @path::text || '/'));

-- name: ListNodeVersions :many
SELECT v.version, v.kind, v.path, ''::text AS body, v.properties, v.drawer, v.schedule, v.todo, v.editor_grn, v.at
FROM cowork_node_versions v JOIN cowork_nodes n ON n.id = v.node_id
WHERE n.org_grn = @org_grn AND v.node_id = @node_id
ORDER BY v.version DESC;

-- name: GetNodeVersion :one
SELECT v.version, v.kind, v.path, v.body, v.properties, v.drawer, v.schedule, v.todo, v.editor_grn, v.at
FROM cowork_node_versions v JOIN cowork_nodes n ON n.id = v.node_id
WHERE n.org_grn = @org_grn AND v.node_id = @node_id AND v.version = @version;

-- name: SearchNodes :many
-- Nodes under the path under ('' for the whole space) whose name or body
-- holds the query, the latest change first. The bots' memory is
-- searched only in the bot's own drawer, reach, which a member has none
-- of, and the trash only when under is in it.
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE n.org_grn = @org_grn AND n.reserved IS NULL
  AND (n.search @@ websearch_to_tsquery('simple'::regconfig, @query::text) OR strpos(lower(n.name), lower(@query::text)) > 0)
  AND (@under::text = '' OR n.path = @under::text OR starts_with(n.path, @under::text || '/'))
  AND (NOT starts_with(n.path, '.memory/') OR (@reach::text <> '' AND starts_with(n.path, @reach::text || '/')))
  AND (starts_with(@under::text, '.trash') OR NOT starts_with(n.path, '.trash/'))
ORDER BY n.changed_at DESC, n.id
LIMIT @max;

-- name: PutNodeFile :exec
INSERT INTO cowork_files (node_id, media_type, data) VALUES (@node_id, @media_type, @data)
ON CONFLICT (node_id) DO UPDATE SET media_type = EXCLUDED.media_type, data = EXCLUDED.data;

-- name: TouchNodeFile :exec
UPDATE cowork_nodes
SET editor_grn = @editor_grn, version = version + 1, changed_at = now()
WHERE id = @id;

-- name: GetNodeFile :one
SELECT f.media_type, f.data FROM cowork_files f JOIN cowork_nodes n ON n.id = f.node_id
WHERE n.org_grn = @org_grn AND f.node_id = @node_id;

-- name: CoworkUsage :one
WITH o AS (SELECT @org_grn::text AS grn)
SELECT (coalesce((SELECT sum(c.size) FROM cowork_nodes c, o WHERE c.org_grn = o.grn), 0)
      + coalesce((SELECT sum(v.size) FROM cowork_node_versions v JOIN cowork_nodes n ON n.id = v.node_id, o
                  WHERE n.org_grn = o.grn), 0)
      + coalesce((SELECT sum(octet_length(m.body)) FROM cowork_room_messages m JOIN cowork_nodes n ON n.id = m.room_id, o
                  WHERE n.org_grn = o.grn), 0))::bigint AS bytes;

-- name: ListNodeTree :many
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE n.org_grn = @org_grn AND NOT starts_with(n.path, '.trash/') AND NOT starts_with(n.path, '.memory/')
ORDER BY n.path COLLATE "C"
LIMIT @max;

-- name: ListNodePins :many
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_pins p JOIN cowork_nodes n ON n.id = p.node_id LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE p.org_grn = @org_grn AND NOT starts_with(n.path, '.trash/') AND NOT starts_with(n.path, '.memory/')
ORDER BY p.pinned_at;

-- name: PinNode :exec
INSERT INTO cowork_pins (node_id, org_grn) VALUES (@node_id, @org_grn)
ON CONFLICT (node_id) DO NOTHING;

-- name: UnpinNode :exec
DELETE FROM cowork_pins WHERE node_id = @node_id AND org_grn = @org_grn;

-- name: CountNodePins :one
SELECT count(*)::integer FROM cowork_pins WHERE org_grn = @org_grn;

-- name: EnsureMemoryDrawer :exec
-- A bot's own drawer in the bots' memory (ADR-0295), made the first
-- time it is reached and kept from then on.
INSERT INTO cowork_nodes (org_grn, path, parent, name, type, drawer, author_grn, editor_grn, size)
SELECT @org_grn, @path, '.memory', @name, 'drawer', d.drawer, @bot_grn, @bot_grn, octet_length(d.drawer::text)
FROM (SELECT @drawer::jsonb AS drawer) AS d
ON CONFLICT (org_grn, path) DO NOTHING;

-- name: DeleteNodeWakes :exec
DELETE FROM cowork_wakes WHERE node_id = @node_id;

-- name: InsertNodeWake :exec
INSERT INTO cowork_wakes (node_id, who, at) VALUES (@node_id, @who, @at)
ON CONFLICT (node_id, who) DO UPDATE SET at = EXCLUDED.at;

-- name: TakeDueWakes :many
-- The wakes whose time came, each deleted as it is taken, so that two
-- processes never take one (ADR-0295).
WITH taken AS (
    DELETE FROM cowork_wakes w
    WHERE (w.node_id, w.who) IN (
        SELECT d.node_id, d.who FROM cowork_wakes d WHERE d.at <= now() ORDER BY d.at LIMIT @max FOR UPDATE SKIP LOCKED
    )
    RETURNING w.node_id, w.who, w.at
)
SELECT n.org_grn, t.node_id, t.who, t.at FROM taken t JOIN cowork_nodes n ON n.id = t.node_id;

-- My schedule and my to-dos (ADR-0294): the caller's own of the whole
-- space, outside the trash and the bots' memory.

-- name: ListMySchedule :many
-- The schedules me attends, or made naming no attendee, that are not
-- over by now, the earliest first.
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       ''::text AS media_type, 0::integer AS file_bytes
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.type = 'schedule'
  AND NOT starts_with(n.path, '.trash/') AND NOT starts_with(n.path, '.memory/')
  AND (n.schedule -> 'attendees' @> jsonb_build_array(@me::text)
       OR (n.author_grn = @me::text AND n.schedule -> 'attendees' = '[]'::jsonb))
  AND coalesce(n.schedule ->> 'end', n.schedule ->> 'start')::timestamptz >= @now::timestamptz
ORDER BY (n.schedule ->> 'start')::timestamptz, n.id
LIMIT @max;

-- name: ListMyTodos :many
-- The to-dos not done that are assigned to me or that me answers for,
-- the earliest due first and the undated last.
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       ''::text AS media_type, 0::integer AS file_bytes
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.type = 'todo'
  AND NOT starts_with(n.path, '.trash/') AND NOT starts_with(n.path, '.memory/')
  AND n.todo ->> 'status' <> 'done'
  AND (n.todo ->> 'assignee' = @me::text OR n.todo ->> 'accountable' = @me::text)
ORDER BY n.todo ->> 'due' NULLS LAST, n.changed_at DESC, n.id
LIMIT @max;

-- name: ListNodeBacklinks :many
-- The nodes outside the trash and the bots' memory whose body links the
-- node target, by path, read by the index of the nodes a body links
-- (ADR-0298).
SELECT n.id, n.path, n.parent, n.name, n.type, n.reserved, ''::text AS body, n.properties, n.drawer, n.schedule, n.todo, n.trashed_from,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, coalesce(octet_length(f.data), 0)::integer AS file_bytes
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id
WHERE n.org_grn = @org_grn AND n.reserved IS NULL
  AND cowork_node_links(n.body) @> ARRAY[@target::text]
  AND NOT starts_with(n.path, '.trash/') AND NOT starts_with(n.path, '.memory/')
ORDER BY n.path COLLATE "C"
LIMIT @max;

-- name: RoomParticipants :many
-- Who of ids is a member or an active registered bot of the
-- organization, with their name; an agent is not one (ADR-0293).
SELECT u.grn::text AS id, u.nickname::text AS name, false::boolean AS bot
FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = ANY(@ids::text[])
UNION ALL
SELECT b.grn::text, b.name::text, true::boolean
FROM registered_bots b
WHERE b.org_grn = @org_grn AND b.state = 'active' AND b.grn = ANY(@ids::text[]);

-- name: JoinableParticipants :many
-- Every member and active registered bot of the organization, the
-- people first, by name.
SELECT p.id::text AS id, p.name::text AS name, p.bot::boolean AS bot FROM (
    SELECT u.grn AS id, u.nickname AS name, false AS bot
    FROM org_members m JOIN users u ON u.grn = m.user_grn WHERE m.org_grn = @org_grn
    UNION ALL
    SELECT b.grn, b.name, true FROM registered_bots b WHERE b.org_grn = @org_grn AND b.state = 'active'
) p
ORDER BY p.bot, p.name, p.id
LIMIT @max;

-- name: ListRoomMembers :many
-- Who is in a room, the first added first. One who has left the
-- organization since keeps their place and the name they had.
SELECT r.member_grn::text AS id, coalesce(u.nickname, b.name, '')::text AS name, (b.grn IS NOT NULL)::boolean AS bot
FROM cowork_room_members r
LEFT JOIN users u ON u.grn = r.member_grn
LEFT JOIN registered_bots b ON b.grn = r.member_grn
WHERE r.room_id = @room_id
ORDER BY r.added_at, r.member_grn;

-- name: KeepRoomMembers :exec
DELETE FROM cowork_room_members WHERE room_id = @room_id AND NOT (member_grn = ANY(@keep::text[]));

-- name: AddRoomMember :exec
INSERT INTO cowork_room_members (room_id, member_grn) VALUES (@room_id, @member_grn) ON CONFLICT DO NOTHING;

-- name: CountRoomMembers :one
SELECT count(*)::int AS members FROM cowork_room_members WHERE room_id = @room_id;

-- name: InRoom :one
SELECT EXISTS (
    SELECT 1 FROM cowork_room_members r JOIN cowork_nodes n ON n.id = r.room_id
    WHERE n.org_grn = @org_grn AND r.room_id = @room_id AND r.member_grn = @member_grn
)::boolean AS found;

-- name: InsertRoomMessage :one
INSERT INTO cowork_room_messages (room_id, sender_grn, body) VALUES (@room_id, @sender_grn, @body)
RETURNING id, seq, sent_at;

-- name: RoomMessages :many
-- A page of a room read newest first, one more than a page long, so the
-- store can tell whether an older page exists. before is a seq, 0 for
-- the latest.
SELECT id, seq, sender_grn, body, sent_at FROM cowork_room_messages
WHERE room_id = @room_id AND (@before::bigint = 0 OR seq < @before)
ORDER BY seq DESC LIMIT @max;

-- name: InsertMeeting :one
INSERT INTO cowork_meetings (room_id, page_id, note_taker, started_by)
VALUES (@room_id, @page_id, sqlc.narg('note_taker'), @started_by)
RETURNING id, started_at;

-- name: ListMeetings :many
-- A room's meetings, the one on now first, then the latest started.
SELECT m.id, m.room_id, m.page_id, p.path, p.name, coalesce(m.note_taker, '')::text AS note_taker, m.started_by,
       m.started_at, m.ended_at
FROM cowork_meetings m JOIN cowork_nodes p ON p.id = m.page_id
WHERE m.room_id = @room_id
ORDER BY (m.ended_at IS NULL) DESC, m.started_at DESC
LIMIT @max;

-- name: LockMeeting :one
SELECT m.id, m.room_id, m.page_id, p.path, p.name, coalesce(m.note_taker, '')::text AS note_taker, m.started_by,
       m.started_at, m.ended_at
FROM cowork_meetings m JOIN cowork_nodes p ON p.id = m.page_id
WHERE m.room_id = @room_id AND m.id = @id
FOR UPDATE OF m;

-- name: EndMeeting :one
UPDATE cowork_meetings SET ended_at = now() WHERE id = @id RETURNING ended_at;
