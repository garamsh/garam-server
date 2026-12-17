-- name: CreateBot :exec
INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- Every bot has an execution row from the transaction that creates
-- it, so the row the fence locks always exists (ADR-0080).
-- name: CreateBotExecution :exec
INSERT INTO bot_executions (bot_grn, updated_at) VALUES ($1, $2);

-- LockBotExecution comes before any read or write of the assignment
-- in the same transaction: bot_executions, then bot_assignments.
-- name: LockBotExecution :one
SELECT bot_grn FROM bot_executions WHERE bot_grn = $1 FOR UPDATE;

-- EndReassignedActivation ends the activation a reassignment leaves
-- behind: the new assignee's runtime activates its own.
-- name: EndReassignedActivation :exec
WITH ended AS (
    UPDATE bot_activations a SET ended_reason = 'reassigned', ended_at = $2
    FROM bot_executions e
    WHERE e.bot_grn = $1 AND a.id = e.activation_id AND a.ended_reason IS NULL
)
UPDATE bot_executions x SET activation_id = NULL, token_hash = NULL, updated_at = $2
WHERE x.bot_grn = $1 AND x.activation_id IS NOT NULL;

-- name: GetBot :one
SELECT * FROM bots WHERE grn = $1;

-- Renaming changes what the organization calls the bot and nothing
-- else (ADR-0119): no assignment, lineage or token moves, and
-- updated_at, which a state report moves, stays.
-- name: RenameBot :one
UPDATE bots SET name = sqlc.narg('name')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- Whether a bot of another organization may send the bot a
-- message (ADR-0321), and nothing else: updated_at, which a state
-- report moves, stays.
-- name: SetBotContactPublic :one
UPDATE bots SET contact_public = sqlc.arg('contact_public')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: ListBotsByOrg :many
SELECT * FROM bots
WHERE org_grn = sqlc.arg('org_grn') AND grn > sqlc.arg('after_grn')
ORDER BY grn
LIMIT sqlc.narg('row_limit');

-- AssignBot writes onto the assignment the bot already has, so a
-- reassignment moves the assignee and raises the epoch that fenced the
-- one it replaces.
-- name: AssignBot :one
INSERT INTO bot_assignments (bot_grn, assignee_grn, epoch, created_at, updated_at)
VALUES (sqlc.arg('bot_grn'), sqlc.arg('assignee_grn'), 1, sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT (bot_grn) DO UPDATE SET
    assignee_grn = excluded.assignee_grn,
    epoch        = bot_assignments.epoch + 1,
    updated_at   = excluded.updated_at
RETURNING *;

-- name: GetBotAssignment :one
SELECT * FROM bot_assignments WHERE bot_grn = $1;

-- name: ListBotAssignmentsByOrg :many
SELECT a.* FROM bot_assignments a
JOIN bots g ON g.grn = a.bot_grn
WHERE g.org_grn = $1
ORDER BY a.bot_grn;

-- ReportBotProvisioningState and ReportBotRuntimeState write at the
-- epoch the bot is currently assigned at; any other epoch matches no
-- row, and a bot with no assignment matches none either.
-- name: ReportBotProvisioningState :one
UPDATE bots SET
    provisioning_state = sqlc.arg('provisioning_state'),
    updated_at         = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
  AND EXISTS (
      SELECT 1 FROM bot_assignments a
      WHERE a.bot_grn = bots.grn AND a.epoch = sqlc.arg('epoch')
  )
RETURNING *;

-- name: ReportBotRuntimeState :one
UPDATE bots SET
    runtime_state = sqlc.arg('runtime_state'),
    updated_at    = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
  AND EXISTS (
      SELECT 1 FROM bot_assignments a
      WHERE a.bot_grn = bots.grn AND a.epoch = sqlc.arg('epoch')
  )
RETURNING *;

-- AssignedBotOrg answers the organization of the bot whose assignment
-- is at epoch, so that a report at any other epoch matches no row.
-- name: AssignedBotOrg :one
SELECT bots.org_grn FROM bots
WHERE bots.grn = sqlc.arg('grn')
  AND EXISTS (
      SELECT 1 FROM bot_assignments a
      WHERE a.bot_grn = bots.grn AND a.epoch = sqlc.arg('epoch')
  );

-- ReportBotPresence keeps the bot's status in the organization's
-- presence, under the write floor ADR-0278 sets: a report of the same
-- status needs the last one older than same_before, and a change of
-- status older than changed_before. One the floor refuses changes
-- nothing.
-- name: ReportBotPresence :exec
INSERT INTO org_presence (org_grn, participant_grn, status, seen_at)
VALUES (sqlc.arg('org_grn'), sqlc.arg('who'), sqlc.arg('status'), sqlc.arg('seen_at'))
ON CONFLICT (org_grn, participant_grn)
DO UPDATE SET status = EXCLUDED.status, seen_at = EXCLUDED.seen_at
WHERE (org_presence.status = EXCLUDED.status AND org_presence.seen_at <= sqlc.arg('same_before'))
   OR (org_presence.status <> EXCLUDED.status AND org_presence.seen_at <= sqlc.arg('changed_before'));

-- SearchBotsByOrg answers the org's bots whose name matches
-- pattern, or whose GRN matches id_pattern, case aside, ordered by GRN.
-- id_pattern is a LIKE pattern over the whole GRN that lib/grn builds,
-- so that no SQL reads a GRN's segments.
-- name: SearchBotsByOrg :many
SELECT * FROM bots
WHERE org_grn = sqlc.arg('org_grn')
  AND (grn ILIKE sqlc.arg('id_pattern') OR name ILIKE sqlc.arg('pattern')::text)
ORDER BY grn;

-- name: CountBotsByOrg :one
-- The bots the organization holds, which deleting the organization
-- removes with it. A bot's assignment goes with the bot and is
-- not counted apart from it.
SELECT count(*) AS bot_count FROM bots WHERE org_grn = $1;

-- AdmitExecution runs the bot execution fence (ADR-0080) as the
-- first statement of a protected write's transaction; the row it locks
-- is held until that transaction ends.
-- name: AdmitExecution :one
SELECT bot_execution_admit(
    sqlc.arg('bot_grn'), sqlc.narg('token_hash')::bytea, sqlc.arg('serial'),
    sqlc.arg('not_before')::timestamptz, sqlc.arg('not_after')::timestamptz
)::text;

-- The execution a token is minted against, held FOR SHARE so a
-- recovery committing first is seen and one committing after waits
-- for the mint (ADR-0100). The assignment is read by a statement of
-- its own after it, so its snapshot is taken once this lock is
-- granted.
-- name: ShareBotLineage :one
SELECT lineage FROM bot_executions WHERE bot_grn = $1 FOR SHARE;

-- name: RecordBotAccessToken :exec
INSERT INTO bot_access_tokens (token_hash, serial, bot_grn, assignee_grn, epoch, lineage,
                          audience_grn, issued_at, expires_at)
VALUES (sqlc.arg('token_hash'), sqlc.arg('serial'), sqlc.arg('bot_grn'), sqlc.arg('assignee_grn'),
        sqlc.arg('epoch'), sqlc.narg('lineage'), sqlc.narg('audience_grn'),
        sqlc.arg('issued_at'), sqlc.arg('expires_at'));

-- Keeps a bot's newest live tokens for the audience just minted
-- for, and its newest live ones in all, which bounds what an
-- assignee's mints can write (ADR-0100), and deletes the rest, the
-- expired ones included, so it is the mint's sweep too. It takes them
-- in token_hash order, as an operator's deletion takes the tokens
-- naming it (000047), and is the one statement of a mint that waits
-- on a token (#1434).
-- name: TrimBotAccessTokens :exec
WITH audience_kept AS (
    SELECT k.token_hash FROM bot_access_tokens k
    WHERE k.bot_grn = sqlc.arg('bot_grn')
      AND k.audience_grn IS NOT DISTINCT FROM sqlc.narg('audience_grn')
      AND k.expires_at > now()
    ORDER BY k.issued_at DESC, k.token_hash DESC
    LIMIT sqlc.arg('keep_per_audience')
), kept AS (
    SELECT k.token_hash FROM bot_access_tokens k
    WHERE k.bot_grn = sqlc.arg('bot_grn') AND k.expires_at > now()
      AND (k.audience_grn IS DISTINCT FROM sqlc.narg('audience_grn')
           OR k.token_hash IN (SELECT a.token_hash FROM audience_kept a))
    ORDER BY k.issued_at DESC, k.token_hash DESC
    LIMIT sqlc.arg('keep_in_all')
), doomed AS MATERIALIZED (
    SELECT t.token_hash FROM bot_access_tokens t
    WHERE t.bot_grn = sqlc.arg('bot_grn')
      AND t.token_hash NOT IN (SELECT c.token_hash FROM kept c)
    ORDER BY t.token_hash
    FOR UPDATE OF t
)
DELETE FROM bot_access_tokens WHERE token_hash IN (SELECT d.token_hash FROM doomed d);

-- The read every request presenting a bot access token takes (ADR-0100):
-- the token's row joined to the bot's assignment and execution as
-- they stand now, so a reassignment or a recovery refuses it from the
-- next request.
-- name: ResolveBotAccessToken :one
SELECT t.bot_grn, t.serial, t.audience_grn, t.issued_at, t.expires_at
FROM bot_access_tokens t
JOIN bot_assignments a
  ON a.bot_grn = t.bot_grn AND a.assignee_grn = t.assignee_grn AND a.epoch = t.epoch
JOIN bot_executions e
  ON e.bot_grn = t.bot_grn AND t.lineage IS NOT DISTINCT FROM e.lineage
WHERE t.token_hash = $1 AND t.expires_at > now();

-- A token as it was minted to be shown to one audience, with no join to
-- the bot's current state: the execution fence judges that, so a
-- token of an earlier epoch or lineage is answered fenced while its row
-- is kept. A mint's sweep and trim delete rows, and a token whose row
-- is gone is not proven.
--
-- A token the caller itself minted for garam proves the bot too: a
-- standalone host's supervisor is the assignee and the lifecycle
-- authority at once, and forwards the bot's own token (ADR-0100).
-- name: GetBotAccessTokenShownTo :one
SELECT bot_grn, serial, audience_grn, issued_at, expires_at
FROM bot_access_tokens
WHERE token_hash = sqlc.arg('token_hash')
  AND (audience_grn = sqlc.arg('caller_grn')
       OR (audience_grn IS NULL AND assignee_grn = sqlc.arg('caller_grn')));

-- GetLatestGeneration answers the generation of the bot's most
-- recent activation, current or ended; no row for a bot never
-- activated.
-- name: GetLatestGeneration :one
SELECT a.generation FROM bot_executions e
JOIN bot_activations a ON a.id = e.latest_activation_id
WHERE e.bot_grn = $1;

-- ListLatestGenerationsByOrg answers GetLatestGeneration for each of
-- the organization's bots that was ever activated.
-- name: ListLatestGenerationsByOrg :many
SELECT e.bot_grn, a.generation FROM bot_executions e
JOIN bot_activations a ON a.id = e.latest_activation_id
JOIN bots g ON g.grn = e.bot_grn
WHERE g.org_grn = $1
ORDER BY e.bot_grn;

-- name: LockExecution :one
SELECT * FROM bot_executions WHERE bot_grn = $1 FOR UPDATE;

-- name: GetExecution :one
SELECT e.bot_grn, e.lineage, e.activation_id, e.latest_activation_id,
       a.generation AS current_generation
FROM bot_executions e
LEFT JOIN bot_activations a ON a.id = e.activation_id
WHERE e.bot_grn = $1;

-- ShareAssignment is taken after LockExecution, never before: the lock
-- order is bot_executions, then bot_assignments. A supervisor
-- assignee is registered only while its registration is current, which
-- a revocation or a replacement ends under the same execution lock
-- (ADR-0082); an operator's record is read on the listener instead.
-- supervisor_registered says whether the assignee holds a current
-- registration; whether the assignee is a supervisor, and so whether
-- that is required, is the caller's to say from its GRN.
-- name: ShareAssignment :one
SELECT a.assignee_grn, a.epoch,
       EXISTS (
           SELECT 1 FROM bot_supervisors s
           WHERE s.grn = a.assignee_grn AND s.bot_grn = a.bot_grn AND s.ended_at IS NULL
       )::boolean AS supervisor_registered
FROM bot_assignments a WHERE a.bot_grn = $1 FOR SHARE OF a;

-- Now is read after the lock it follows was granted, so an expiry is
-- judged at that instant and not when the transaction began.
-- name: Now :one
SELECT clock_timestamp()::timestamptz;

-- Introspect answers in one statement, so from one snapshot, the
-- assignment, the execution and whether the certificate is current.
-- name: Introspect :one
SELECT e.activation_id, a.generation AS current_generation,
       s.assignee_grn AS assignee, s.epoch AS epoch,
       bot_credential_current(
           e.bot_grn, sqlc.arg('serial'),
           sqlc.arg('not_before')::timestamptz, sqlc.arg('not_after')::timestamptz
       )::boolean AS credential_current
FROM bot_executions e
LEFT JOIN bot_assignments s ON s.bot_grn = e.bot_grn
LEFT JOIN bot_activations a ON a.id = e.activation_id
WHERE e.bot_grn = sqlc.arg('bot_grn');

-- name: CredentialCurrent :one
SELECT bot_credential_current(
    sqlc.arg('bot_grn'), sqlc.arg('serial'),
    sqlc.arg('not_before')::timestamptz, sqlc.arg('not_after')::timestamptz
)::boolean;

-- name: Admit :one
SELECT bot_execution_admit(
    sqlc.arg('bot_grn'), sqlc.narg('token_hash')::bytea, sqlc.arg('serial'),
    sqlc.arg('not_before')::timestamptz, sqlc.arg('not_after')::timestamptz
)::text;

-- name: GetActivationByRequest :one
SELECT * FROM bot_activations WHERE bot_grn = $1 AND request_id = $2;

-- name: GetActivation :one
SELECT * FROM bot_activations WHERE bot_grn = $1 AND id = $2;

-- name: InsertActivation :one
INSERT INTO bot_activations (
    id, bot_grn, request_id, generation, epoch, lineage, audience_grn,
    grant_id, operation_ref, replaces_activation_id, token_version, created_at
) VALUES (
    sqlc.arg('id'), sqlc.arg('bot_grn'), sqlc.arg('request_id'),
    sqlc.arg('generation'), sqlc.arg('epoch'), sqlc.narg('lineage'),
    sqlc.arg('audience_grn'), sqlc.arg('grant_id'), sqlc.narg('operation_ref'),
    sqlc.narg('replaces_activation_id'), 1, sqlc.arg('created_at')
)
RETURNING *;

-- name: EndActivation :exec
UPDATE bot_activations SET ended_reason = $2, ended_at = $3
WHERE id = $1 AND ended_reason IS NULL;

-- name: RemintActivation :one
UPDATE bot_activations SET token_version = token_version + 1
WHERE id = $1
RETURNING *;

-- name: InstallActivation :exec
UPDATE bot_executions SET
    activation_id        = sqlc.arg('activation_id'),
    latest_activation_id = sqlc.arg('activation_id'),
    token_hash           = sqlc.arg('token_hash'),
    updated_at           = sqlc.arg('updated_at')
WHERE bot_grn = sqlc.arg('bot_grn');

-- name: ReplaceToken :exec
UPDATE bot_executions SET token_hash = $2, updated_at = $3
WHERE bot_grn = $1;

-- name: ClearActivation :exec
UPDATE bot_executions SET activation_id = NULL, token_hash = NULL, updated_at = $2
WHERE bot_grn = $1;

-- name: MoveLineage :exec
UPDATE bot_executions SET
    lineage       = sqlc.arg('lineage'),
    activation_id = NULL,
    token_hash    = NULL,
    updated_at    = sqlc.arg('updated_at')
WHERE bot_grn = sqlc.arg('bot_grn');

-- name: GetRecovery :one
SELECT * FROM bot_recoveries WHERE bot_grn = $1 AND request_id = $2;

-- name: InsertRecovery :exec
INSERT INTO bot_recoveries (
    bot_grn, request_id, operation_ref, body_sha256, lineage, created_at
) VALUES ($1, $2, $3, $4, $5, $6);

-- A managed creation writes these four in one transaction, the
-- execution row before the assignment: the lock order every
-- transaction follows (ADR-0080).
-- ListBotEvents answers a bot's latest changes of state, newest
-- first (migration 000102).
-- name: ListBotEvents :many
SELECT * FROM bot_events
WHERE bot_grn = sqlc.arg('bot_grn')
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (at, id) < (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_id')::bigint))
ORDER BY at DESC, id DESC
LIMIT sqlc.arg('row_limit');

-- name: CreateManagedBot :exec
INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at, name)
VALUES ($1, $2, $3, $4, $5, $5, sqlc.narg('name'));

-- The execution starts in a lineage holding no credential, so
-- bot_credential_current refuses every certificate of the bot
-- until its initial issuance records one.
-- name: CreateFencedExecution :exec
INSERT INTO bot_executions (bot_grn, lineage, updated_at)
VALUES ($1, $2, $3);

-- name: AssignFirst :one
INSERT INTO bot_assignments (bot_grn, assignee_grn, epoch, created_at, updated_at)
VALUES ($1, $2, 1, $3, $3)
RETURNING epoch;

-- name: InsertManagedCreation :exec
INSERT INTO bot_managed_creations (
    bot_grn, audience_grn, controller_grn, request_id, operation_ref,
    epoch, lineage, created_at, name
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg('name'));

-- name: IsManagedCreation :one
SELECT EXISTS (SELECT 1 FROM bot_managed_creations WHERE bot_grn = $1);

-- name: GetManagedCreation :one
SELECT * FROM bot_managed_creations WHERE bot_grn = $1;

-- name: GetManagedCreationByReference :one
SELECT * FROM bot_managed_creations WHERE operation_ref = $1;

-- Standalone approvals and supervisors (ADR-0082).

-- name: InsertEnrollment :execrows
INSERT INTO bot_enrollments (
    id, org_grn, bot_grn, supervisor_grn, host_name,
    expected_assignee_grn, expected_epoch, request_id,
    approved_by, secret_sha256, expires_at, created_at, placement, bot_request_id
) VALUES (
    sqlc.arg('id'), sqlc.arg('org_grn'), sqlc.arg('bot_grn'), sqlc.arg('supervisor_grn'),
    sqlc.arg('host_name'), sqlc.narg('expected_assignee_grn'), sqlc.narg('expected_epoch'), sqlc.arg('request_id'),
    sqlc.arg('approved_by'), sqlc.arg('secret_sha256'), sqlc.arg('expires_at'), sqlc.arg('created_at'),
    sqlc.arg('placement'), sqlc.narg('bot_request_id')
)
ON CONFLICT (org_grn, request_id) DO NOTHING;

-- name: GetEnrollmentByRequest :one
SELECT * FROM bot_enrollments WHERE org_grn = $1 AND request_id = $2;

-- name: GetEnrollment :one
SELECT * FROM bot_enrollments WHERE org_grn = $1 AND id = $2;

-- name: GetEnrollmentBySecret :one
SELECT * FROM bot_enrollments WHERE secret_sha256 = $1;

-- name: GetEnrollmentByID :one
SELECT * FROM bot_enrollments WHERE id = $1;

-- LockEnrollment is what withdrawing and spending an approval
-- serialize on, taken after the execution row where both are taken.
-- name: LockEnrollment :one
SELECT * FROM bot_enrollments WHERE id = $1 FOR UPDATE;

-- name: WithdrawEnrollment :exec
UPDATE bot_enrollments SET withdrawn_at = $2
WHERE id = $1 AND withdrawn_at IS NULL AND consumed_at IS NULL;

-- name: WithdrawPendingEnrollments :exec
UPDATE bot_enrollments SET withdrawn_at = $2
WHERE bot_grn = $1 AND withdrawn_at IS NULL AND consumed_at IS NULL;

-- name: SpendEnrollment :exec
UPDATE bot_enrollments SET
    consumed_at                = sqlc.arg('consumed_at'),
    request_sha256             = sqlc.arg('request_sha256'),
    epoch                      = sqlc.arg('epoch'),
    lineage                    = sqlc.arg('lineage'),
    replaced_activation_id     = sqlc.narg('replaced_activation_id')
WHERE id = sqlc.arg('id');

-- ReassignSupervisor moves a supervisor-held bot to its replacement
-- only from the assignment the approval expected; any other matches
-- no row.
-- name: ReassignSupervisor :one
UPDATE bot_assignments SET
    assignee_grn = sqlc.arg('assignee_grn'),
    epoch        = epoch + 1,
    updated_at   = sqlc.arg('updated_at')
WHERE bot_grn = sqlc.arg('bot_grn')
  AND assignee_grn = sqlc.arg('expected_assignee_grn')
  AND epoch = sqlc.arg('expected_epoch')
RETURNING epoch;

-- name: InsertSupervisor :exec
INSERT INTO bot_supervisors (grn, bot_grn, enrollment_id, host_name, registered_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetSupervisor :one
SELECT * FROM bot_supervisors WHERE grn = $1;

-- name: LockSupervisor :one
SELECT * FROM bot_supervisors WHERE grn = $1 FOR UPDATE;

-- name: EndCurrentSupervisor :exec
UPDATE bot_supervisors SET ended_at = $2 WHERE bot_grn = $1 AND ended_at IS NULL;

-- name: EndSupervisor :exec
UPDATE bot_supervisors SET ended_at = $2 WHERE grn = $1 AND ended_at IS NULL;

-- A member hosts the bot a request of theirs created (ADR-0315).

-- HostableRequest answers the organization and the bot of a request
-- made of person while it is accepted and the person is a member. It
-- reads the request table internal/botrequest keeps, because a
-- spending reads it in its own transaction: HoldHostableRequest.
-- name: HostableRequest :one
SELECT r.org_grn, r.bot_grn::text AS bot_grn
FROM bot_creation_requests r
JOIN org_members m ON m.org_grn = r.org_grn AND m.user_grn = r.person_grn
WHERE r.id = sqlc.arg('id') AND r.person_grn = sqlc.arg('person_grn')
  AND r.state = 'accepted' AND r.bot_grn IS NOT NULL;

-- HoldHostableRequest is HostableRequest holding the membership until
-- the spending commits, so a removal waits for it and its sweep of the
-- member's hosts (HostsOfMember) finds the supervisor it registered.
-- name: HoldHostableRequest :one
SELECT r.bot_grn::text AS bot_grn
FROM bot_creation_requests r
JOIN org_members m ON m.org_grn = r.org_grn AND m.user_grn = r.person_grn
WHERE r.id = sqlc.arg('id') AND r.person_grn = sqlc.arg('person_grn')
  AND r.state = 'accepted' AND r.bot_grn IS NOT NULL
FOR SHARE OF m;

-- name: CurrentHostOfRequest :one
SELECT s.* FROM bot_supervisors s
JOIN bot_enrollments e ON e.id = s.enrollment_id
WHERE e.bot_request_id = $1 AND s.ended_at IS NULL;

-- name: HostsOfMember :many
SELECT s.grn FROM bot_supervisors s
JOIN bot_enrollments e ON e.id = s.enrollment_id
WHERE e.org_grn = sqlc.arg('org_grn') AND e.approved_by = sqlc.arg('person_grn')
  AND e.bot_request_id IS NOT NULL AND s.ended_at IS NULL
ORDER BY s.registered_at, s.grn;

-- name: SetSupervisorIsolation :execrows
UPDATE bot_supervisors SET isolation = $2 WHERE grn = $1 AND ended_at IS NULL;

-- A supervisor's credential and tokens under standalone-enrollment.v2
-- (ADR-0100 G1d). Every read joins the registration and requires it
-- not to have ended, so a revocation or a replacement refuses the
-- credential and every token from the next request.

-- A retried spending re-issues the credential: deleting the row takes
-- every token minted under it.
-- name: DeleteSupervisorCredential :exec
DELETE FROM supervisor_credentials WHERE supervisor_grn = $1;

-- name: InsertSupervisorCredential :exec
INSERT INTO supervisor_credentials (supervisor_grn, credential_hash, issued_at) VALUES ($1, $2, $3);

-- name: GetSupervisorCredentialHolder :one
SELECT c.id, c.supervisor_grn
FROM supervisor_credentials c
JOIN bot_supervisors s ON s.grn = c.supervisor_grn
WHERE c.credential_hash = $1 AND s.ended_at IS NULL;

-- An exchange holds the credential's row while it records and trims,
-- so two exchanges at once leave no more live tokens than the bound.
-- name: LockSupervisorCredential :one
SELECT id FROM supervisor_credentials WHERE id = $1 FOR UPDATE;

-- name: RecordSupervisorToken :exec
WITH swept AS (
    DELETE FROM supervisor_tokens
    WHERE credential_id = sqlc.arg('credential_id') AND expires_at <= now()
)
INSERT INTO supervisor_tokens (token_hash, credential_id, issued_at, expires_at)
VALUES (sqlc.arg('token_hash'), sqlc.arg('credential_id'), sqlc.arg('issued_at'), sqlc.arg('expires_at'));

-- name: TrimSupervisorTokens :exec
DELETE FROM supervisor_tokens t
WHERE t.credential_id = sqlc.arg('credential_id')
  AND t.token_hash NOT IN (
      SELECT k.token_hash FROM supervisor_tokens k
      WHERE k.credential_id = sqlc.arg('credential_id')
      ORDER BY k.issued_at DESC, k.token_hash DESC
      LIMIT sqlc.arg('keep'));

-- name: ResolveSupervisorToken :one
SELECT c.supervisor_grn, t.issued_at, t.expires_at
FROM supervisor_tokens t
JOIN supervisor_credentials c ON c.id = t.credential_id
JOIN bot_supervisors s ON s.grn = c.supervisor_grn
WHERE t.token_hash = $1 AND t.expires_at > now() AND s.ended_at IS NULL;

-- A agent-enrollment.v1 approval (ADR-0102), with the bot and
-- assignment a replacement expects (ADR-0107). Either unique key
-- refusing the row writes nothing, and the caller reads what holds it.
-- name: InsertEnrollmentApproval :execrows
INSERT INTO bot_enrollment_approvals (
    id, org_grn, request_id, placement, audience_grn, assignee_grn, operation_ref, created_at,
    replaced_bot_grn, expected_assignee_grn, expected_epoch, name
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, sqlc.narg('name'))
ON CONFLICT DO NOTHING;

-- name: GetEnrollmentApprovalByRequest :one
SELECT * FROM bot_enrollment_approvals WHERE org_grn = $1 AND request_id = $2;

-- name: GetEnrollmentApproval :one
SELECT * FROM bot_enrollment_approvals WHERE org_grn = $1 AND id = $2;

-- LockEnrollmentApproval is what concurrent admissions of one approval
-- serialize on: the first spends it and the rest read what it wrote.
-- name: LockEnrollmentApproval :one
SELECT * FROM bot_enrollment_approvals WHERE id = $1 FOR UPDATE;

-- name: SpendEnrollmentApproval :exec
UPDATE bot_enrollment_approvals SET bot_grn = $2, admitted_at = $3 WHERE id = $1;

-- name: SpendReplacementApproval :exec
UPDATE bot_enrollment_approvals SET admitted_epoch = $2, admitted_lineage = $3, admitted_at = $4
WHERE id = $1;

-- The admitted replacement a reference spent, which a first activation
-- after it may carry (ADR-0107).
-- name: GetAdmittedReplacementByReference :one
SELECT * FROM bot_enrollment_approvals
WHERE operation_ref = $1 AND replaced_bot_grn IS NOT NULL AND admitted_at IS NOT NULL;

-- ListEnrollments pages an organization's approvals oldest first,
-- selecting no secret hash, key fingerprint, request digest or
-- certificate: what an administrator reads of them in a list.
-- name: ListEnrollments :many
SELECT id, placement, bot_grn, supervisor_grn, host_name, expected_assignee_grn, expected_epoch,
       approved_by, expires_at, created_at, withdrawn_at, consumed_at, epoch
FROM bot_enrollments
WHERE org_grn = sqlc.arg('org_grn')
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (created_at, id) > (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_id')::uuid))
ORDER BY created_at, id
LIMIT sqlc.narg('row_limit');

-- ListSupervisors pages an organization's supervisor registrations,
-- current and ended, oldest first, with the epoch their enrollment
-- assigned, the latest activation of their bot at that epoch, the
-- isolation their host reported and, for a member's host, the member
-- (ADR-0315). It selects no serial or credential.
-- name: ListSupervisors :many
SELECT s.grn, s.bot_grn, s.enrollment_id, s.host_name, s.registered_at, s.ended_at, s.isolation,
       e.placement, e.epoch,
       (SELECT max(a.created_at) FROM bot_activations a
        WHERE a.bot_grn = s.bot_grn AND a.epoch = e.epoch)::timestamptz AS last_activated_at,
       COALESCE(CASE WHEN e.bot_request_id IS NOT NULL THEN e.approved_by END, '')::text AS hosted_by,
       COALESCE(u.nickname, '') AS hosted_by_name
FROM bot_supervisors s
JOIN bot_enrollments e ON e.id = s.enrollment_id
LEFT JOIN users u ON u.grn = e.approved_by AND e.bot_request_id IS NOT NULL
WHERE e.org_grn = sqlc.arg('org_grn')
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (s.registered_at, s.grn) > (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_grn')::text))
ORDER BY s.registered_at, s.grn
LIMIT sqlc.narg('row_limit');
