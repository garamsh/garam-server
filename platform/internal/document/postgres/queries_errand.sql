-- name: HoldErrandOwner :one
-- The person, held against another press of theirs.
SELECT grn FROM users WHERE grn = @owner_grn FOR NO KEY UPDATE;

-- name: HoldErrandMember :one
SELECT user_grn FROM org_members
WHERE org_grn = @org_grn AND user_grn = @owner_grn AND suspended_at IS NULL
FOR SHARE;

-- name: HoldErrandBot :one
-- A personal bot of the person, held against its deletion and its
-- switch. Its name is the one people read (garam ADR-0401).
SELECT coalesce(display_name, name)::text AS name, look, switched_off_at FROM personal_bots
WHERE grn = @bot_grn AND owner_grn = @owner_grn
FOR SHARE;

-- name: OrgHasErrands :one
SELECT errands FROM orgs WHERE grn = @org_grn;

-- name: GetErrand :one
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND id = @id;

-- name: HoldErrand :one
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND id = @id FOR UPDATE;

-- name: LiveErrands :many
SELECT * FROM cowork_errands WHERE node_id = ANY(@nodes::uuid[]) AND state <> 'over';

-- name: CountLiveErrands :one
SELECT count(*) FROM cowork_errands WHERE owner_grn = @owner_grn AND state <> 'over';

-- name: InsertErrand :exec
INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, bot_look)
VALUES (@owner_grn, @id, @org_grn, @node_id, @bot_grn, @bot_name, sqlc.narg('bot_look'));

-- name: EndErrand :execrows
UPDATE cowork_errands SET state = 'over', since = now(), over_why = @why::text
WHERE node_id = @node_id AND state <> 'over';

-- name: AwaitErrand :exec
-- An errand that waits for its bot's PC, again. start_over has its next
-- run begin a new conversation.
UPDATE cowork_errands
SET state = 'waiting', since = now(), session_id = NULL, run_key = NULL, heard_at = NULL, stopped_why = NULL,
    start_over = @start_over
WHERE owner_grn = @owner_grn AND id = @id;

-- name: HoldErrandSession :one
-- The session a run is taken in, held against its end.
SELECT id FROM sessions WHERE id = @id AND user_grn = @owner_grn FOR KEY SHARE;

-- name: ErrandBotPC :one
SELECT pc FROM personal_bots WHERE grn = @bot_grn AND owner_grn = @owner_grn;

-- name: LastErrandConversation :one
-- The conversation the task and the bot were last in; 0 where none was
-- begun.
SELECT coalesce(max(conversation), 0)::int FROM cowork_errands WHERE node_id = @node_id AND bot_grn = @bot_grn;

-- name: TakeErrand :one
UPDATE cowork_errands
SET state = 'working', since = now(), runs = runs + 1, session_id = @session_id::uuid, run_key = @run_key::text,
    heard_at = now(), conversation = @conversation::int, fresh = @fresh, stopped_why = NULL, start_over = false
WHERE owner_grn = @owner_grn AND id = @id
RETURNING *;

-- name: HearErrand :one
-- A request in a run counts as a word of its key. It finds nothing
-- where the run is not the one at work.
UPDATE cowork_errands e SET heard_at = now()
FROM orgs o
WHERE e.owner_grn = @owner_grn AND e.id = @id AND e.bot_grn = @bot_grn AND e.state = 'working' AND e.runs = @run
  AND e.session_id = @session_id::uuid AND e.run_key = @run_key::text
  AND e.heard_at > now() - make_interval(secs => @unheard_seconds::int)
  AND o.grn = e.org_grn AND o.errands
RETURNING e.*;

-- name: LapseErrand :execrows
-- A run whose key was not heard in time, written as the clock has it.
UPDATE cowork_errands
SET state = 'stopped', since = heard_at + make_interval(secs => @unheard_seconds::int), stopped_why = 'unheard'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working'
  AND heard_at <= now() - make_interval(secs => @unheard_seconds::int);

-- name: StopErrand :execrows
UPDATE cowork_errands SET state = 'stopped', since = now(), stopped_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working' AND runs = @run AND session_id = @session_id::uuid
  AND heard_at > now() - make_interval(secs => @unheard_seconds::int);

-- name: ErrandsOfPC :many
-- What waits for a bot of the PC, and what the session has in hand.
SELECT e.* FROM cowork_errands e JOIN orgs o ON o.grn = e.org_grn AND o.errands
WHERE e.owner_grn = @owner_grn
  AND (e.state = 'waiting' AND EXISTS (
        SELECT 1 FROM personal_bots b WHERE b.grn = e.bot_grn AND b.owner_grn = e.owner_grn AND b.pc = @pc::text)
    OR e.state = 'working' AND e.session_id = @session_id::uuid)
ORDER BY e.since, e.id;

-- name: ErrandWaits :one
-- Whether an errand waits for a bot the PC of the runner says it has.
SELECT EXISTS (
    SELECT 1 FROM cowork_errands e
    JOIN orgs o ON o.grn = e.org_grn AND o.errands
    JOIN presence_states p ON p.participant_grn = e.bot_grn AND p.runner = @runner
    WHERE e.owner_grn = @owner_grn AND e.state = 'waiting'
      AND e.since > now() - make_interval(secs => @wait_seconds::int));

-- name: ErrandOwnerIn :one
SELECT EXISTS (SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @owner_grn);

-- name: StopWaitingErrand :exec
-- An errand that waited too long, written as the clock has it.
UPDATE cowork_errands SET state = 'stopped', since = @since, stopped_why = 'waited'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'waiting';

-- name: EndErrandOf :execrows
UPDATE cowork_errands SET state = 'over', since = now(), over_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state <> 'over';

-- name: LiveErrandsOfOwner :many
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND state <> 'over' ORDER BY made_at, id;

-- name: AskErrand :one
-- A run whose write waits on the owner.
UPDATE cowork_errands SET state = 'asking', since = now()
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working' AND runs = @run
RETURNING *;

-- name: PutErrandReads :one
-- The pages the run's conversation reads. runs is 0 where the run is
-- not the errand's last.
WITH e AS (
    SELECT node_id, org_grn, bot_grn, conversation FROM cowork_errands
    WHERE owner_grn = @owner_grn AND id = @id AND runs = @run::int AND conversation IS NOT NULL
), kept AS (
    INSERT INTO cowork_errand_reads (node_id, org_grn, bot_grn, conversation, page_id)
    SELECT e.node_id, e.org_grn, e.bot_grn, e.conversation, p.id FROM e, unnest(@pages::uuid[]) AS p(id)
    ON CONFLICT DO NOTHING
)
SELECT count(*)::int AS runs FROM e;

-- name: PutTaskErrandReads :exec
-- The pages the conversation of a task's errand reads.
INSERT INTO cowork_errand_reads (node_id, org_grn, bot_grn, conversation, page_id)
SELECT @task::uuid, @org_grn::text, @bot_grn::text, @conversation::int, p.id FROM unnest(@pages::uuid[]) AS p(id)
ON CONFLICT DO NOTHING;

-- name: AnyPageMarked :one
-- Whether the pages ids, or a comment on one, bear the mark of outside
-- words or are not known to be without it.
SELECT EXISTS (
    SELECT 1 FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[]) AND n.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM cowork_comments c WHERE c.node_id = ANY(@ids::uuid[]) AND c.outside IS NOT FALSE
);

-- name: ErrandReads :many
-- What a conversation of the task and the bot has read.
SELECT page_id FROM cowork_errand_reads
WHERE node_id = @node_id AND org_grn = @org_grn::text AND bot_grn = @bot_grn AND conversation = @conversation
ORDER BY page_id;

-- name: ErrandPages :many
-- Which of the pages ids are there, whether each is one of roots or
-- beneath one, and whether a public link opens it.
WITH RECURSIVE up AS (
    SELECT n.id AS page, n.id, n.parent_id, n.listed_only FROM cowork_nodes n
    WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[]) AND n.trashed_at IS NULL
    UNION ALL
    SELECT up.page, p.id, p.parent_id, p.listed_only FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT u.page, (array_agg(u.id) && @roots::uuid[])::boolean AS beneath,
       (count(l.node_id) > 0 AND NOT bool_or(u.listed_only AND NOT u.id = ANY(coalesce(l.restricted, '{}'))))::boolean AS public
FROM up u LEFT JOIN cowork_publications l ON l.node_id = u.page
GROUP BY u.page;

-- name: ErrandLists :many
-- Whom each list that holds the pages ids names: the page's own, where
-- it is shared only to those listed, and that of each such page above
-- it. A share of a page alone counts on that page. through is a member
-- of a team on the list, a registered bot where its owner is in the
-- team too, as the policy feed says it (policy_entity_state).
WITH RECURSIVE up AS (
    SELECT n.id AS page, n.id, n.parent_id, n.listed_only FROM cowork_nodes n
    WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[])
    UNION ALL
    SELECT up.page, p.id, p.parent_id, p.listed_only FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT u.page, u.id AS list, coalesce(s.recipient_grn, '')::text AS who, false::boolean AS through
FROM up u LEFT JOIN cowork_shares s ON s.node_id = u.id AND (u.id = u.page OR NOT s.page_only)
WHERE u.listed_only
UNION
SELECT u.page, u.id, m.member_grn, true
FROM up u JOIN cowork_shares s ON s.node_id = u.id AND (u.id = u.page OR NOT s.page_only)
JOIN group_members m ON m.group_grn = s.recipient_grn
LEFT JOIN registered_bots b ON b.grn = m.member_grn
WHERE u.listed_only AND (b.grn IS NULL
   OR EXISTS (SELECT 1 FROM group_members o WHERE o.group_grn = m.group_grn AND o.member_grn = b.owner_grn));

-- name: ErrandBots :many
-- The bots each of the pages ids is shared with, by themselves or by a
-- team they are in. What every member reads a bot does not: it reads by
-- a share (sendDocumentDefault).
WITH RECURSIVE up AS (
    SELECT n.id AS page, n.id, n.parent_id FROM cowork_nodes n
    WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[])
    UNION ALL
    SELECT up.page, p.id, p.parent_id FROM up JOIN cowork_nodes p ON p.id = up.parent_id
), given AS (
    SELECT u.page, s.recipient_grn FROM up u JOIN cowork_shares s ON s.node_id = u.id AND (u.id = u.page OR NOT s.page_only)
)
SELECT g.page, g.recipient_grn AS bot FROM given g
WHERE NOT EXISTS (SELECT 1 FROM users p WHERE p.grn = g.recipient_grn)
  AND NOT EXISTS (SELECT 1 FROM groups t WHERE t.grn = g.recipient_grn)
UNION
SELECT g.page, m.member_grn FROM given g JOIN group_members m ON m.group_grn = g.recipient_grn
LEFT JOIN registered_bots b ON b.grn = m.member_grn
WHERE NOT EXISTS (SELECT 1 FROM users p WHERE p.grn = m.member_grn)
  AND (b.grn IS NULL OR EXISTS (SELECT 1 FROM group_members o WHERE o.group_grn = m.group_grn AND o.member_grn = b.owner_grn));

-- name: OrgReaders :many
-- Whoever of the organization a policy may let read a page.
SELECT DISTINCT p.grn, coalesce(p.owner_grn, '')::text AS owner FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.active ORDER BY p.grn LIMIT @max;

-- name: OrgBots :many
-- OrgReaders, of the bots alone.
SELECT DISTINCT p.grn, coalesce(p.owner_grn, '')::text AS owner FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.active AND p.bot ORDER BY p.grn LIMIT @max;

-- name: ReadersAmong :many
-- OrgReaders, of those of ids alone.
SELECT DISTINCT p.grn, coalesce(p.owner_grn, '')::text AS owner FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.active AND p.grn = ANY(@ids::text[]) ORDER BY p.grn;

-- name: ErrandStamp :one
-- What decides who reads the pages ids beside a policy the organization
-- wrote, and whether the policy service has yet to be told of a change
-- to it. A mark set aside is one it is not told of again.
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[])
    UNION
    SELECT p.id, p.parent_id FROM up JOIN cowork_nodes p ON p.id = up.parent_id
), teams AS (
    SELECT g.grn FROM groups g WHERE g.org_grn = @org_grn
)
SELECT EXISTS (
    SELECT 1 FROM policy_outbox o WHERE o.set_aside_at IS NULL AND CASE o.entity_type
        WHEN 'Iam::Document' THEN cowork_document_id(o.entity_id) IN (SELECT up.id FROM up)
        WHEN 'Iam::Listing' THEN cowork_document_id(o.entity_id) IN (SELECT up.id FROM up)
        WHEN 'Iam::DocumentAccess' THEN split_part(o.entity_id, ' ', 2) = @org_grn
            OR cowork_document_id(split_part(o.entity_id, ' ', 2)) IN (SELECT up.id FROM up)
        WHEN 'Iam::User' THEN o.entity_id IN (SELECT m.user_grn FROM org_members m WHERE m.org_grn = @org_grn)
        WHEN 'Iam::Bot' THEN o.entity_id IN (SELECT b.grn FROM cowork_parties b WHERE b.org_grn = @org_grn AND b.bot)
        WHEN 'Iam::BotLink' THEN o.entity_id IN (SELECT b.grn FROM cowork_parties b WHERE b.org_grn = @org_grn AND b.bot)
        WHEN 'Iam::RoleLink' THEN split_part(o.entity_id, ' ', 1) = @org_grn
        WHEN 'Iam::Team' THEN o.entity_id IN (SELECT teams.grn FROM teams)
        WHEN 'Iam::TeamLink' THEN split_part(o.entity_id, ' ', 1) IN (SELECT teams.grn FROM teams)
        ELSE false END
)::boolean AS unsettled,
md5(concat_ws('|',
    (SELECT cowork_default_role FROM orgs WHERE grn = @org_grn),
    (SELECT string_agg(n.id || ' ' || cowork_reach(n.id), ',' ORDER BY n.id) FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[])),
    (SELECT string_agg(m.user_grn || ' ' || m.role || ' ' || (m.suspended_at IS NULL), ',' ORDER BY m.user_grn) FROM org_members m WHERE m.org_grn = @org_grn),
    (SELECT string_agg(b.grn || ' ' || b.active || ' ' || coalesce(b.owner_grn, ''), ',' ORDER BY b.grn, b.active) FROM cowork_parties b WHERE b.org_grn = @org_grn AND b.bot),
    (SELECT string_agg(g.group_grn || ' ' || g.member_grn, ',' ORDER BY g.group_grn, g.member_grn) FROM group_members g WHERE g.group_grn IN (SELECT teams.grn FROM teams)),
    (SELECT string_agg(g.group_grn || ' ' || g.resource_grn || ' ' || g.role, ',' ORDER BY g.group_grn, g.resource_grn) FROM group_grants g WHERE g.group_grn IN (SELECT teams.grn FROM teams))
))::text AS stamp;

-- name: InsertErrandQuestion :exec
INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said, key_version)
VALUES (@id, @node_id, @owner_grn, @errand_id, @conversation, @said, @key_version);

-- name: LastErrandQuestions :many
-- The last question of each live errand on the pages, with its answer.
SELECT q.id, q.node_id, q.owner_grn, q.errand_id, q.conversation, q.at, q.said, q.key_version,
       a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM cowork_errands e
CROSS JOIN LATERAL (
    SELECT * FROM cowork_errand_questions l WHERE l.owner_grn = e.owner_grn AND l.errand_id = e.id ORDER BY l.seq DESC LIMIT 1
) q
LEFT JOIN cowork_errand_answers a ON a.node_id = q.node_id AND a.question_id = q.id
WHERE e.node_id = ANY(@nodes::uuid[]) AND e.state <> 'over';

-- name: GetErrandQuestion :one
SELECT q.id, q.node_id, q.owner_grn, q.errand_id, q.conversation, q.at, q.said, q.key_version,
       a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM cowork_errand_questions q
LEFT JOIN cowork_errand_answers a ON a.node_id = q.node_id AND a.question_id = q.id
WHERE q.owner_grn = @owner_grn AND q.errand_id = @errand_id AND q.id = @id;

-- name: InsertErrandAnswer :exec
INSERT INTO cowork_errand_answers (node_id, question_id, said, key_version)
VALUES (@node_id, @question_id, @said, @key_version);

-- name: LetErrandPage :exec
-- The session is the owner's that let it, and the audit's alone.
WITH let AS (
    INSERT INTO cowork_errand_pages (org_grn, owner_grn, errand_id, question_id, page_id, conversation, opens, readers)
    VALUES (@org_grn::text, @owner_grn, @errand_id, @question_id, @page_id, @conversation, @opens, @readers::text[])
    RETURNING *
)
INSERT INTO cowork_errand_events (org_grn, owner_grn, errand_id, node_id, bot_grn, state, run, session_id, let_page, let_opens, let_readers)
SELECT e.org_grn, e.owner_grn, e.id, e.node_id, e.bot_grn, e.state, e.runs, @session_id::uuid, let.page_id, let.opens, let.readers
FROM let JOIN cowork_errands e ON e.owner_grn = let.owner_grn AND e.id = let.errand_id AND e.org_grn = let.org_grn;

-- name: ErrandLets :many
-- What the owner let a live errand have, in the conversation.
SELECT p.page_id, p.opens, p.readers FROM cowork_errand_pages p
JOIN cowork_errands e ON e.owner_grn = p.owner_grn AND e.id = p.errand_id AND e.org_grn = p.org_grn AND e.state <> 'over'
WHERE p.owner_grn = @owner_grn AND p.errand_id = @errand_id
  AND (p.opens OR p.conversation = @conversation::int);

-- name: TaskErrandLets :many
-- What the owner let an errand of a task have: in the conversation, and
-- of a page it may read in every one. The caller holds that the errand
-- is live.
SELECT page_id, opens, readers FROM cowork_errand_pages
WHERE org_grn = @org_grn::text AND owner_grn = @owner_grn AND errand_id = @errand_id
  AND (opens OR conversation = @conversation::int);

-- name: LetTaskErrandPage :exec
-- A page the owner of an errand of a task let it read, or tell the
-- task's readers of. The press is the base's record.
INSERT INTO cowork_errand_pages (org_grn, owner_grn, errand_id, question_id, page_id, conversation, opens, readers)
VALUES (@org_grn::text, @owner_grn, @errand_id, @question_id, @page_id, @conversation, @opens, @readers::text[]);
