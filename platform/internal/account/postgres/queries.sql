-- name: OrgsOf :many
SELECT org_grn FROM org_members WHERE user_grn = $1 ORDER BY org_grn;

-- The organizations a person is in, and those that keep a connection they
-- made before they left.
-- name: OrgsToHold :many
SELECT m.org_grn FROM org_members m WHERE m.user_grn = @user_grn
UNION
SELECT c.org_grn FROM connections c WHERE c.connected_by = @user_grn
ORDER BY org_grn;

-- How long the transaction waits for a lock before it is refused.
-- name: BoundLockWait :exec
SELECT set_config('lock_timeout', @wait::text, true);

-- The lock on the pages of each organization, as LockPages of the org
-- queries takes one's, in the order a user's deletion takes them.
-- name: LockOrgPages :exec
SELECT pg_advisory_xact_lock(hashtextextended(o.org_grn, 0))
FROM (SELECT unnest(@org_grns::text[]) AS org_grn ORDER BY org_grn) o;

-- name: LockOrgs :exec
SELECT 1 FROM orgs WHERE grn = ANY(@org_grns::text[]) ORDER BY grn FOR UPDATE;

-- name: LockUser :one
SELECT deletion_requested_at, deletion_due_at, deletion_started_at FROM users WHERE grn = $1 FOR UPDATE;

-- name: GetDeletion :one
SELECT deletion_requested_at, deletion_due_at, deletion_started_at FROM users WHERE grn = $1;

-- The organizations a person owns that no other owner is active in,
-- whether or not the person is suspended there.
-- name: OwnedAlone :many
SELECT o.grn, o.name
FROM org_members m JOIN orgs o ON o.grn = m.org_grn
WHERE m.user_grn = @user_grn AND m.role = 'owner'
  AND NOT EXISTS (SELECT 1 FROM org_members other
                  WHERE other.org_grn = m.org_grn AND other.user_grn <> m.user_grn
                    AND other.role = 'owner' AND other.suspended_at IS NULL)
ORDER BY o.grn;

-- name: CountConnectionsOf :one
SELECT count(*) FROM connections WHERE connected_by = $1;

-- name: RequestDeletion :one
UPDATE users SET deletion_requested_at = now(),
    deletion_due_at = now() + make_interval(secs => @wait_seconds::float8)
WHERE grn = @grn RETURNING deletion_requested_at, deletion_due_at;

-- name: SuspendMemberships :exec
UPDATE org_members m SET suspended_at = u.deletion_requested_at, suspended_by_deletion = true
FROM users u WHERE u.grn = $1 AND m.user_grn = u.grn AND m.suspended_at IS NULL;

-- name: EndSessionsOf :exec
DELETE FROM sessions WHERE user_grn = $1;

-- The sessions of devices but the one named: a browser's stay, and so
-- does the one the deletion is taken back with.
-- name: EndDeviceSessionsOf :exec
DELETE FROM sessions WHERE user_grn = @user_grn AND kind = 'cli'
  AND id IS DISTINCT FROM sqlc.narg('kept')::uuid;

-- name: EndDeviceApprovalsOf :exec
DELETE FROM device_authorizations WHERE user_grn = @user_grn::text;

-- name: EndPreviewsOf :exec
DELETE FROM preview_sessions WHERE user_grn = $1;

-- name: EndConnectionFlowsOf :exec
DELETE FROM connection_flows WHERE user_grn = $1;

-- What is held for a person whose account had its first identifier names
-- them for the minutes it lasts.
-- name: EndHeldSignInsOf :exec
DELETE FROM held_sign_ins WHERE former_grn = $1::text;

-- name: EndChatSignOutsOf :exec
DELETE FROM chat_sign_outs WHERE user_grn = $1;

-- name: EndPresenceOf :exec
DELETE FROM presence_runners WHERE owner_grn = $1;

-- name: EndBotCredentialsOf :exec
DELETE FROM registered_bot_credentials c USING registered_bots b
WHERE b.grn = c.bot_grn AND b.owner_grn = $1;

-- name: ResumeMemberships :exec
UPDATE org_members SET suspended_at = NULL, suspended_by_deletion = false
WHERE user_grn = $1 AND suspended_by_deletion;

-- name: CancelDeletion :exec
UPDATE users SET deletion_requested_at = NULL, deletion_due_at = NULL, deletion_started_at = NULL WHERE grn = $1;

-- name: RecordDeletion :exec
INSERT INTO audit_account_events (subject_grn, change) VALUES ($1, $2);

-- An account whose erasing did not finish is past its date too.
-- name: Due :many
SELECT grn FROM users
WHERE deletion_due_at <= now() ORDER BY deletion_due_at, grn;

-- One process erases an account at a time. The lock is the connection's.
-- name: TryErasing :one
SELECT pg_try_advisory_lock(hashtextextended('erasing ' || @user_grn::text, 0));

-- name: LeaveErasing :exec
SELECT pg_advisory_unlock(hashtextextended('erasing ' || @user_grn::text, 0));

-- name: BeginErasing :exec
UPDATE users SET deletion_started_at = now() WHERE grn = $1;

-- The organizations whose pages, seats or mail go with the account's row,
-- which its triggers and cascades take the locks of. The person is in none
-- of them any more.
-- name: OrgsToClear :many
SELECT b.org_grn FROM bot_memory_owners b WHERE b.owner_grn = @user_grn
UNION
SELECT r.org_grn FROM registered_bots r WHERE r.owner_grn = @user_grn
UNION
SELECT c.org_grn FROM connections c WHERE c.connected_by = @user_grn
ORDER BY org_grn;

-- What a bot of theirs wrote to a seat no bot sits at: the next bot there
-- would read it.
-- name: EraseSeatMail :exec
DELETE FROM bot_seat_mail m USING registered_bots b
WHERE b.owner_grn = $1 AND m.from_bot_grn = b.grn;

-- What they accepted for a bot of theirs.
-- name: EraseSkillAcceptances :exec
DELETE FROM org_skill_acceptances WHERE accepted_by = $1;

-- What waits for them to take (ADR-0473), which nobody else can.
-- name: EraseKeptSecrets :exec
DELETE FROM kept_secrets WHERE for_grn = $1;

-- name: EraseInboxRows :exec
DELETE FROM inbox_rows WHERE owner_grn = sqlc.arg(user_grn)::text
    OR owner_grn IN (SELECT b.grn FROM registered_bots b WHERE b.owner_grn = sqlc.arg(user_grn)::text);

-- The events not yet swept that tell them or a bot of theirs.
-- name: EraseCoworkEvents :exec
DELETE FROM cowork_events WHERE reader_grn = sqlc.arg(user_grn)::text
    OR reader_grn IN (SELECT b.grn FROM registered_bots b WHERE b.owner_grn = sqlc.arg(user_grn)::text);

-- name: EraseChatMarksOf :exec
DELETE FROM org_chat_reads WHERE reader_grn = $1;

-- name: EraseChatSettingsOf :exec
DELETE FROM org_chat_settings WHERE owner_grn = $1;

-- name: EraseRoomPlaces :exec
DELETE FROM cowork_room_members WHERE member_grn = $1;

-- What was said of the presence of a bot of theirs, by its own process.
-- name: EraseBotRunners :exec
DELETE FROM presence_runners p USING registered_bots b WHERE b.owner_grn = $1 AND p.owner_grn = b.grn;

-- What another computer said of the person or of their bots: their own
-- says no more.
-- name: ErasePresenceStates :exec
DELETE FROM presence_states WHERE participant_grn = @user_grn
    OR participant_grn IN (SELECT b.grn FROM registered_bots b WHERE b.owner_grn = @user_grn);

-- name: ErasePresence :exec
DELETE FROM org_presence WHERE participant_grn = @user_grn
    OR participant_grn IN (SELECT b.grn FROM registered_bots b WHERE b.owner_grn = @user_grn);

-- What leaving an organization did not take: a copy of another person's
-- page is of no organization.
-- name: EraseSharesWith :exec
DELETE FROM cowork_shares WHERE recipient_grn = $1;

-- name: EraseIntro :exec
DELETE FROM contact_intros WHERE entry_grn = $1;

-- A file staged for an order that was never placed.
-- name: EraseStagedFiles :exec
DELETE FROM store_files WHERE owner_grn = $1 AND order_id IS NULL;

-- name: EraseErrandPages :exec
DELETE FROM cowork_errand_pages WHERE owner_grn = $1;

-- The work stays the organization's, without the bot's name and look.
-- name: UnnameErrandBots :exec
UPDATE cowork_errands SET bot_name = '', bot_look = NULL
WHERE owner_grn = $1 AND (bot_name <> '' OR bot_look IS NOT NULL);

-- The log of changes stays the organization's. It loses the names of the
-- person's own bots, and the sign-in each line of theirs was made with.
-- name: UnnameChangedBots :exec
UPDATE org_changes c SET item_name = NULL, before = nullif(c.before - 'name', '{}'), after = nullif(c.after - 'name', '{}')
FROM registered_bots b
WHERE b.owner_grn = $1 AND c.org_grn = b.org_grn AND c.item = b.grn;

-- name: EraseChangeSessions :exec
UPDATE org_changes SET session_id = NULL WHERE actor_grn = sqlc.arg(user_grn)::text AND session_id IS NOT NULL;

-- name: EraseAccountEvents :exec
DELETE FROM audit_account_events WHERE subject_grn = $1;

-- name: EraseUser :exec
DELETE FROM users WHERE grn = $1;

-- name: CountOverdue :one
SELECT count(*) FROM users WHERE deletion_due_at <= now() - make_interval(secs => @past_seconds::float8);

-- name: WaitingAccounts :many
SELECT grn, deletion_requested_at, deletion_due_at, deletion_started_at FROM users
WHERE deletion_requested_at IS NOT NULL ORDER BY grn;

-- name: DeletionEvents :many
SELECT subject_grn, change, recorded_at FROM audit_account_events
WHERE change IN ('deletion_requested', 'deletion_cancelled', 'deleted') ORDER BY id;

-- Every organization with its owners who are active, or suspended by
-- having asked for the deletion of their account where leaving is true.
-- name: OrganizationsOwned :many
SELECT o.grn, o.created_at,
    COALESCE(array_agg(m.user_grn ORDER BY m.user_grn) FILTER (WHERE m.user_grn IS NOT NULL), '{}')::text[] AS owners
FROM orgs o LEFT JOIN org_members m ON m.org_grn = o.grn AND m.role = 'owner'
    AND (m.suspended_at IS NULL OR (@leaving::boolean AND m.suspended_by_deletion))
GROUP BY o.grn, o.created_at ORDER BY o.grn;

-- name: AccountGRNs :many
SELECT grn FROM users ORDER BY grn;

-- The database keeps which ledgers were saved from it, so a ledger is not
-- taken for one of the database it replaced.
-- name: KeepLedger :one
INSERT INTO account_deletion_ledgers (id) VALUES ($1) RETURNING saved_at;

-- name: KeptLedgers :many
SELECT id, (restored_at IS NOT NULL)::boolean AS restored FROM account_deletion_ledgers;

-- name: KeepCarried :exec
INSERT INTO account_deletion_ledgers (id, saved_at, restored_at) VALUES ($1, $2, now());

-- A migration registers this app of garam's own, at a moment no two
-- databases share and every backup of one holds.
-- name: DatabaseBegan :one
SELECT created_at FROM apps WHERE grn = 'grn:root/iam/app/garam-bot-connector';

-- name: LedgerTimes :one
SELECT now()::timestamptz AS now,
    greatest('-infinity', (SELECT max(created_at) FROM users), (SELECT max(created_at) FROM orgs))::timestamptz AS newest_at;

-- An account is recorded as deleted once, whenever that was.
-- name: RestoreEvent :exec
INSERT INTO audit_account_events (subject_grn, change, recorded_at)
SELECT @subject_grn, @change, @recorded_at
WHERE NOT EXISTS (SELECT 1 FROM audit_account_events e
    WHERE e.subject_grn = @subject_grn AND e.change = @change AND (e.recorded_at = @recorded_at OR e.change = 'deleted'));

-- name: RestoreDeletion :exec
UPDATE users SET deletion_requested_at = @requested_at, deletion_due_at = @due_at, deletion_started_at = @started_at
WHERE grn = @grn;

-- Makes one more owner of an organization, who is active and not being
-- deleted.
-- name: HandOver :exec
INSERT INTO org_members AS m (org_grn, user_grn, role, created_at)
SELECT @org_grn, u.grn, 'owner', now() FROM users u WHERE u.grn = @user_grn AND u.deletion_requested_at IS NULL
ON CONFLICT (org_grn, user_grn) DO UPDATE SET role = 'owner', suspended_at = NULL, suspended_by_deletion = false;

-- Every sign-in there is, whatever is short of one, and what the bots of
-- people's own computers sign in with.
-- name: EndEverySignIn :exec
WITH devices AS (DELETE FROM device_authorizations),
    previews AS (DELETE FROM preview_sessions),
    flows AS (DELETE FROM connection_flows),
    codes AS (DELETE FROM email_codes),
    states AS (DELETE FROM oauth_states),
    held AS (DELETE FROM held_sign_ins),
    signouts AS (DELETE FROM chat_sign_outs),
    bots AS (DELETE FROM registered_bot_credentials)
DELETE FROM sessions;

-- The rows others hold of the person's copies of pages, which go with
-- the account: the base takes them back by the link.
-- name: TakeBackOwnCopies :exec
INSERT INTO cowork_events (kind, reader_grn, link, locator)
SELECT 'gone', '', 'grn:root/iam/document/' || c.id::text, '*' FROM cowork_copies c WHERE c.owner_grn = $1;
