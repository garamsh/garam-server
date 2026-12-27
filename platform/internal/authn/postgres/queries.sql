-- A session is pruned once nothing it holds is live: its token, and a
-- CLI session's refresh token too (ADR-0120). One that names the way its
-- person signed in by holds that way until it is written, and waits for
-- one that is being taken off: it is made while the account has the way
-- or not at all.
-- name: CreateSession :execrows
WITH way AS (
    SELECT w.user_grn FROM user_sign_ins w
    WHERE w.user_grn = @user_grn AND w.kind = sqlc.narg('signed_in_by') FOR KEY SHARE
), pruned AS (
    DELETE FROM sessions WHERE expires_at <= now()
        AND (refresh_expires_at IS NULL OR refresh_expires_at <= now())
)
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, signed_in_by)
SELECT @token_hash, @user_grn, @created_at, @expires_at, sqlc.narg('signed_in_by')
WHERE sqlc.narg('signed_in_by')::text IS NULL OR EXISTS (SELECT 1 FROM way);

-- name: CreateCLISession :exec
WITH pruned AS (
    DELETE FROM sessions WHERE expires_at <= now()
        AND (refresh_expires_at IS NULL OR refresh_expires_at <= now())
)
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, kind, name, refresh_hash, refresh_expires_at, signed_in_by)
VALUES ($1, $2, $3, $4, 'cli', sqlc.narg('name'), $5, $6, sqlc.narg('signed_in_by'));

-- Refreshing replaces both tokens of a live CLI session in one write,
-- so the refresh token it spent buys nothing again.
-- name: RefreshCLISession :one
UPDATE sessions
SET token_hash = sqlc.arg('token_hash'), expires_at = sqlc.arg('expires_at'),
    refresh_hash = sqlc.arg('next_refresh_hash'), refresh_expires_at = sqlc.arg('refresh_expires_at')
WHERE refresh_hash = sqlc.arg('refresh_hash') AND refresh_expires_at > now() AND kind = 'cli'
  AND cnf_jkt IS NULL AND (name IS NULL OR name <> ALL(sqlc.arg('native_clients')::text[]))
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.grn = sessions.user_grn AND u.deletion_requested_at IS NOT NULL)
RETURNING *;

-- A device's session is bound to a key (ADR-0362 decision 8): the
-- refresh token buys the next pair only for a proof by that key, so a
-- refresh with another key's proof updates no row and spends nothing.
-- name: CreateDeviceSession :execrows
WITH way AS (
    SELECT w.user_grn FROM user_sign_ins w
    WHERE w.user_grn = @user_grn AND w.kind = sqlc.narg('signed_in_by') FOR KEY SHARE
), pruned AS (
    DELETE FROM sessions WHERE expires_at <= now()
        AND (refresh_expires_at IS NULL OR refresh_expires_at <= now())
)
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, kind, name, refresh_hash, refresh_expires_at,
                      cnf_jkt, device_name, last_used_at, authenticated_at, signed_in_by)
SELECT @token_hash, @user_grn, @created_at, @expires_at, 'cli', sqlc.arg('name'), @refresh_hash, @refresh_expires_at,
       sqlc.arg('cnf_jkt'), sqlc.narg('device_name'), @created_at, sqlc.arg('authenticated_at'), sqlc.narg('signed_in_by')
WHERE sqlc.narg('signed_in_by')::text IS NULL OR EXISTS (SELECT 1 FROM way);

-- name: RefreshDeviceSession :one
-- A refresh keeps the token it spent for a minute, for the device whose
-- answer was lost. Presented again it is taken once more, and the pair
-- that answer carried dies; a next token already spent has moved
-- previous_refresh_hash past it.
UPDATE sessions
SET token_hash = sqlc.arg('token_hash'), expires_at = sqlc.arg('expires_at'),
    refresh_hash = sqlc.arg('next_refresh_hash'), refresh_expires_at = sqlc.arg('refresh_expires_at'),
    previous_refresh_hash = CASE WHEN refresh_hash = sqlc.arg('refresh_hash') THEN refresh_hash END,
    previous_refresh_until = CASE WHEN refresh_hash = sqlc.arg('refresh_hash') THEN now() + interval '1 minute' END,
    last_used_at = now()
WHERE (refresh_hash = sqlc.arg('refresh_hash')
       OR (previous_refresh_hash = sqlc.arg('refresh_hash') AND previous_refresh_until > now()))
  AND refresh_expires_at > now() AND kind = 'cli'
  AND cnf_jkt = sqlc.arg('cnf_jkt') AND name = sqlc.arg('name')
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.grn = sessions.user_grn AND u.deletion_requested_at IS NOT NULL)
RETURNING *;

-- name: ListUserSessions :many
SELECT * FROM sessions
WHERE user_grn = $1 AND (expires_at > now() OR refresh_expires_at > now())
ORDER BY created_at DESC, id;

-- Revoking a session ends the sign-in it belongs to: the sign-in's row
-- goes, and every session a web client opened from it with it (garam
-- ADR 0340).
-- name: RevokeUserSession :execrows
DELETE FROM sessions WHERE id = (
    SELECT coalesce(s.signed_in_from, s.id) FROM sessions s
    WHERE s.user_grn = $1 AND s.id = $2);

-- A session is read with whether its account is being deleted, which the
-- store refuses it for (garam ADR-0420), and with when its person signed
-- in: a web client's session was opened from that sign-in, and a
-- device's from the sign-in its code was issued on, whose time it keeps.
-- One that keeps none reads as of no time. The way that sign-in came by
-- is read the same.
-- name: GetSession :one
SELECT sqlc.embed(s),
       coalesce(o.created_at, CASE WHEN s.cnf_jkt IS NULL THEN s.created_at ELSE s.authenticated_at END)::timestamptz
           AS signed_in_at,
       coalesce(CASE WHEN o.id IS NULL THEN s.signed_in_by ELSE o.signed_in_by END, '')::text AS came_by,
       (u.deletion_requested_at IS NOT NULL)::boolean AS closing
FROM sessions s JOIN users u ON u.grn = s.user_grn LEFT JOIN sessions o ON o.id = s.signed_in_from
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND (s.kind <> 'chat' OR @chat::boolean);

-- A token the issuer signed names the session it was exchanged from by
-- id, and introspection asks whether that row is still live
-- (ADR-0141).
-- name: GetSessionByID :one
SELECT sqlc.embed(s),
       coalesce(o.created_at, CASE WHEN s.cnf_jkt IS NULL THEN s.created_at ELSE s.authenticated_at END)::timestamptz
           AS signed_in_at,
       coalesce(CASE WHEN o.id IS NULL THEN s.signed_in_by ELSE o.signed_in_by END, '')::text AS came_by,
       (u.deletion_requested_at IS NOT NULL)::boolean AS closing
FROM sessions s JOIN users u ON u.grn = s.user_grn LEFT JOIN sessions o ON o.id = s.signed_in_from
WHERE s.id = $1 AND s.expires_at > now() AND s.kind <> 'chat';

-- Signing out ends the sign-in, on whichever host it is asked on.
-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = (
    SELECT coalesce(s.signed_in_from, s.id) FROM sessions s WHERE s.token_hash = $1);

-- Issuing writes nothing once max_live states are live, which is what
-- bounds the write rate an unauthenticated caller can drive on
-- /auth/login/{provider}: at most max_live rows per flow lifetime,
-- however many processes serve the endpoint. The prune runs whether or
-- not the insert does, so a refused issue still sweeps what lapsed and
-- the table cannot wedge full of dead rows. The count reads the
-- statement's own snapshot, so it sees rows this same statement prunes
-- — the bound it enforces is conservative, never loose.
-- name: IssueOAuthState :execrows
WITH pruned AS (
    DELETE FROM oauth_states WHERE expires_at <= now()
)
INSERT INTO oauth_states (state_hash, expires_at, return_path, age_confirmed, add_for)
SELECT $1, $2, sqlc.narg('return_path'), sqlc.arg('age_confirmed'), sqlc.narg('add_for')
WHERE (SELECT count(*) FROM oauth_states live WHERE live.expires_at > now()) < sqlc.arg('max_live')::bigint;

-- name: ConsumeOAuthState :one
DELETE FROM oauth_states WHERE state_hash = $1 AND expires_at > now()
RETURNING return_path, age_confirmed, add_for;

-- name: ReadOAuthState :one
SELECT return_path, age_confirmed, add_for FROM oauth_states WHERE state_hash = $1 AND expires_at > now();

-- FindSignIn answers the account a way to sign in leads to. An account
-- with the way's former identifier and no way yet is given this one, by
-- the same statement: of two at once, the second waits and answers none,
-- and the next statement finds the row of the first.
-- name: FindSignIn :one
WITH held AS (
    SELECT s.user_grn FROM user_sign_ins s
    WHERE s.kind = @kind AND s.value_hash = @value_hash
), taken AS (
    INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at)
    SELECT @kind, @value_hash, u.grn, now() FROM users u
    WHERE u.grn = sqlc.narg('former')::text
      AND NOT EXISTS (SELECT 1 FROM held)
      AND NOT EXISTS (SELECT 1 FROM user_sign_ins s WHERE s.user_grn = u.grn)
    ON CONFLICT DO NOTHING
    RETURNING user_grn
)
SELECT user_grn FROM held UNION ALL SELECT user_grn FROM taken;

-- An account with the way's former identifier and no way yet is the one
-- it leads to, so no other is made for it. One with another way took this
-- one off.
-- name: CreateSignIn :execrows
INSERT INTO user_sign_ins (kind, value_hash, user_grn, created_at, address_hash, address_relayed)
SELECT @kind, @value_hash, @user_grn, now(), sqlc.narg('address_hash'), @address_relayed
WHERE NOT EXISTS (SELECT 1 FROM users u WHERE u.grn = sqlc.narg('former')::text AND u.grn <> @user_grn
    AND NOT EXISTS (SELECT 1 FROM user_sign_ins s WHERE s.user_grn = u.grn))
ON CONFLICT DO NOTHING;

-- name: RecordSignInAddress :exec
UPDATE user_sign_ins SET address_hash = sqlc.narg('address_hash'), address_relayed = @address_relayed
WHERE kind = @kind AND value_hash = @value_hash;

-- How the accounts that have an address are signed in to. An email way is
-- known by its own hash, whatever wrote it.
-- name: KindsOfAddress :many
SELECT DISTINCT kind FROM user_sign_ins
WHERE address_hash = @address_hash OR (kind = 'email' AND value_hash = @address_hash) ORDER BY kind;

-- name: ListSignIns :many
SELECT kind, created_at FROM user_sign_ins WHERE user_grn = $1 ORDER BY created_at, kind;

-- Whether an account has the address, by any way, as KindsOfAddress has it.
-- name: HasAddress :one
SELECT EXISTS (SELECT 1 FROM user_sign_ins WHERE user_grn = @user_grn
    AND (address_hash = @address_hash OR (kind = 'email' AND value_hash = @address_hash)));

-- Holds an account while its ways to sign in change, one change after
-- another, and says whether it is being deleted.
-- name: LockAccount :one
SELECT (deletion_requested_at IS NOT NULL)::boolean AS closing FROM users WHERE grn = $1 FOR NO KEY UPDATE;

-- Holds the sign-in a change is made on, so one that ends meanwhile
-- changes nothing. It is locked after the account and before what goes
-- with it, as signing out takes them.
-- name: LockSignIn :one
SELECT id FROM sessions WHERE id = $1 FOR KEY SHARE;

-- name: SignInOwner :one
SELECT user_grn FROM user_sign_ins WHERE kind = @kind AND value_hash = @value_hash;

-- name: AddPasswordCredential :execrows
INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at)
VALUES (@user_grn, @verifier, now(), now()) ON CONFLICT DO NOTHING;

-- name: DeleteSignIn :exec
DELETE FROM user_sign_ins WHERE user_grn = @user_grn AND kind = @kind;

-- A password belongs to the ways that ask for one.
-- name: DeleteUnusedPassword :exec
DELETE FROM password_credentials p WHERE p.user_grn = @user_grn
  AND NOT EXISTS (SELECT 1 FROM user_sign_ins s WHERE s.user_grn = p.user_grn AND s.kind IN ('username', 'email'));

-- What a taken-off way opened ends in statements of their own, after the
-- way is gone, so each sees what was made while it was being taken. An
-- approval comes first: a device that redeems it meanwhile is waited for,
-- and its session ended after. A session is ended by its sign-in, and
-- what a web client opened from it goes with it. With until, what was
-- signed in to later stays.
-- name: EndApprovalsOfWay :exec
DELETE FROM device_authorizations
WHERE user_grn = @user_grn AND (signed_in_by IS NULL OR signed_in_by = @kind::text)
  AND (sqlc.narg('until')::timestamptz IS NULL OR decided_at <= sqlc.narg('until'));

-- name: EndSessionsOfWay :exec
DELETE FROM sessions
WHERE user_grn = @user_grn AND signed_in_from IS NULL
  AND (signed_in_by IS NULL OR signed_in_by = @kind::text)
  AND (sqlc.narg('until')::timestamptz IS NULL OR coalesce(authenticated_at, created_at) <= sqlc.narg('until'));

-- Preview sessions name the user and no sign-in, so all of them go.
-- name: EndPreviews :exec
DELETE FROM preview_sessions
WHERE user_grn = @user_grn AND (sqlc.narg('until')::timestamptz IS NULL OR created_at <= sqlc.narg('until'));

-- What was proven by a way up to a time and still waits for its person.
-- name: DropHeldOfWay :exec
DELETE FROM held_sign_ins WHERE kind = @kind AND value_hash = @value_hash
  AND expires_at - make_interval(secs => @ttl_seconds::float8) <= @until::timestamptz;

-- name: RecordSignInChange :exec
INSERT INTO audit_account_events (subject_grn, change, sign_in_kind)
VALUES (@subject_grn, @change, @kind::text);

-- The changes to an account's ways to sign in, the newest first. One that
-- 000247's way down left without its kind names no way.
-- name: SignInChanges :many
SELECT change, sign_in_kind::text AS kind, recorded_at FROM audit_account_events
WHERE subject_grn = @subject_grn AND change IN ('sign_in_added', 'sign_in_removed')
  AND sign_in_kind IS NOT NULL AND recorded_at > now() - make_interval(secs => @within_seconds::float8)
ORDER BY recorded_at DESC, id DESC;

-- name: PruneHeldSignIns :exec
DELETE FROM held_sign_ins WHERE token_hash IN (
    SELECT lapsed.token_hash FROM held_sign_ins lapsed WHERE lapsed.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- name: HoldSignIn :exec
INSERT INTO held_sign_ins (token_hash, kind, value_hash, former_grn, nickname, address_hash, address_relayed,
                           address_vouched, return_path, add_for, expires_at)
VALUES (@token_hash, @kind, @value_hash, sqlc.narg('former_grn'), @nickname, sqlc.narg('address_hash'), @address_relayed,
        @address_vouched, @return_path, sqlc.narg('add_for'), now() + make_interval(secs => @ttl_seconds::float8));

-- name: GetHeldSignIn :one
SELECT * FROM held_sign_ins WHERE token_hash = $1 AND expires_at > now();

-- Of two that use one held sign-in at once, the second waits and finds
-- none, or finds it where the first gave it back.
-- name: SpendHeldSignIn :execrows
DELETE FROM held_sign_ins WHERE token_hash = $1 AND expires_at > now();

-- name: PruneSignInGrants :exec
DELETE FROM sign_in_grants WHERE session_id IN (
    SELECT lapsed.session_id FROM sign_in_grants lapsed WHERE lapsed.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- name: KeepSignInGrant :exec
INSERT INTO sign_in_grants (session_id, sealed_token, expires_at)
SELECT s.id, @sealed_token, now() + make_interval(secs => @ttl_seconds::float8) FROM sessions s WHERE s.token_hash = @token_hash;

-- name: GetSignInGrant :one
SELECT g.sealed_token, s.token_hash FROM sign_in_grants g JOIN sessions s ON s.id = g.session_id
WHERE g.session_id = $1 AND g.expires_at > now();

-- name: CreatePasswordCredential :exec
INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at)
VALUES ($1, $2, $3, $4);

-- name: GetPasswordCredential :one
SELECT verifier FROM password_credentials WHERE user_grn = $1;

-- A re-hash writes only over the verifier the sign-in checked: a
-- password changed in between keeps the new one.
-- name: ReplacePasswordVerifier :execrows
UPDATE password_credentials SET verifier = sqlc.arg('verifier'), updated_at = sqlc.arg('updated_at')
WHERE user_grn = sqlc.arg('user_grn') AND verifier = sqlc.arg('held');

-- Changing a password is one statement, so the new verifier, the end of
-- every other sign-in and the event of it commit together or not at all
-- (ADR-0378). It writes only over the verifier the current password was
-- checked against, so of two changes on one password one changes. The
-- sign-in the kept session belongs to stays whole; a kept session that
-- is gone keeps nothing. A device sign-in approved and not yet redeemed
-- would open a session after this, so it goes too. Preview sessions and
-- their unused codes name the user and no session, so all of them go.
-- name: ChangePassword :execrows
WITH changed AS (
    UPDATE password_credentials SET verifier = sqlc.arg('verifier'), updated_at = now()
    WHERE user_grn = sqlc.arg('user_grn')::text AND verifier = sqlc.arg('held')
    RETURNING user_grn
), ended AS (
    DELETE FROM sessions s USING changed
    WHERE s.user_grn = changed.user_grn
      AND coalesce(s.signed_in_from, s.id) IS DISTINCT FROM
          (SELECT coalesce(k.signed_in_from, k.id) FROM sessions k WHERE k.id = sqlc.arg('keep'))
), approvals AS (
    DELETE FROM device_authorizations d USING changed WHERE d.user_grn = changed.user_grn
), previews AS (
    DELETE FROM preview_sessions p USING changed WHERE p.user_grn = changed.user_grn
)
INSERT INTO audit_account_events (subject_grn, change)
SELECT user_grn, 'password_changed' FROM changed;

-- Holds the attempts of one kind until the transaction ends, so that
-- those recorded at once are counted one after another.
-- name: LockAttempts :exec
SELECT pg_advisory_xact_lock(hashtextextended('attempts/' || @kind::text, 0));

-- How long the transaction waits for a lock before it is refused.
-- name: BoundLockWait :exec
SELECT set_config('lock_timeout', @wait::text, true);

-- Whether each bound of a password verification has room (ADR-0415).
-- What lapsed is counted in none, and this deletes nothing. A password
-- change and a sign-in from a known browser have no client, so each is
-- counted for its holder and its name alone, and no other bound counts
-- it.
-- name: PasswordAttemptHasRoom :one
SELECT ((SELECT count(*) FROM password_attempts live WHERE live.holder = @holder AND live.expires_at > now()) < @max_per_holder::bigint
    AND (SELECT count(*) FROM password_attempts live WHERE live.name = @name AND live.expires_at > now()) < @max_per_name::bigint
    AND (@client::text = '' OR (
        (SELECT count(*) FROM password_attempts live WHERE live.client = @client AND live.expires_at > now()) < @max_per_client::bigint
        AND (@network::text = '' OR (
            (SELECT count(*) FROM password_attempts live WHERE live.network = @network AND live.expires_at > now()) < @max_per_network::bigint
            AND (SELECT count(*) FROM password_attempts live WHERE live.name = @name AND live.network = @network AND live.expires_at > now()) < @max_per_name_and_network::bigint))
        AND (SELECT count(*) FROM password_attempts live WHERE live.client <> '' AND live.expires_at > now()) < @max_live::bigint)))::boolean AS room;

-- Leaves a row that is being released, which goes by itself, so that an
-- attempt waits for no row under the lock.
-- name: PrunePasswordAttempts :exec
DELETE FROM password_attempts WHERE attempt_id IN (
    SELECT lapsed.attempt_id FROM password_attempts lapsed WHERE lapsed.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- name: InsertPasswordAttempt :exec
INSERT INTO password_attempts (attempt_id, client, network, holder, name, expires_at)
VALUES (@attempt_id, @client, @network, @holder, @name, @expires_at);

-- name: ReleasePasswordAttempt :exec
DELETE FROM password_attempts WHERE attempt_id = $1;

-- Whether each bound of a sign-up without an invitation has room
-- (ADR-0353), as PasswordAttemptHasRoom answers it.
-- name: SignUpHasRoom :one
SELECT ((SELECT count(*) FROM sign_up_attempts live WHERE live.client = @client AND live.expires_at > now()) < @max_per_client::bigint
    AND (@network::text = '' OR (SELECT count(*) FROM sign_up_attempts live WHERE live.network = @network AND live.expires_at > now()) < @max_per_network::bigint)
    AND (SELECT count(*) FROM sign_up_attempts live WHERE live.expires_at > now()) < @max_live::bigint)::boolean AS room;

-- name: PruneSignUpAttempts :exec
DELETE FROM sign_up_attempts WHERE attempt_id IN (
    SELECT lapsed.attempt_id FROM sign_up_attempts lapsed WHERE lapsed.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- name: InsertSignUpAttempt :exec
INSERT INTO sign_up_attempts (attempt_id, client, network, expires_at)
VALUES (@attempt_id, @client, @network, @expires_at);

-- Issuing writes nothing once max_live authorizations are live, which
-- bounds the write rate an unauthenticated caller can drive on
-- /auth/device as ADR-0030 bounds /auth/login (ADR-0120). The prune
-- keeps a lapsed row an hour, so a late poll still reads expired_token.
-- name: IssueDeviceAuthorization :execrows
WITH pruned AS (
    DELETE FROM device_authorizations WHERE expires_at <= now() - interval '1 hour'
)
INSERT INTO device_authorizations
    (device_code_hash, user_code_hash, client_name, interval_seconds, created_at, expires_at)
SELECT $1, $2, sqlc.narg('client_name'), $3, now(), now() + make_interval(secs => sqlc.arg('ttl_seconds')::double precision)
WHERE (SELECT count(*) FROM device_authorizations live WHERE live.expires_at > now()) < sqlc.arg('max_live')::bigint;

-- A code is decided once, while it is live, and by a person whose way in
-- is still theirs, as CreateSession has it. The session it opens is one
-- of that way.
-- name: DecideDeviceAuthorization :execrows
WITH way AS (
    SELECT w.user_grn FROM user_sign_ins w
    WHERE w.user_grn = @user_grn AND w.kind = sqlc.narg('signed_in_by') FOR KEY SHARE
)
UPDATE device_authorizations
SET decision = @decision, user_grn = @user_grn, decided_at = now(), signed_in_by = sqlc.narg('signed_in_by')
WHERE user_code_hash = @user_code_hash AND decision IS NULL AND expires_at > now()
  AND (sqlc.narg('signed_in_by')::text IS NULL OR EXISTS (SELECT 1 FROM way));

-- name: LockDeviceAuthorization :one
SELECT device_code_hash, client_name, interval_seconds, decision, user_grn, signed_in_by,
       expires_at <= clock_timestamp() AS expired,
       (last_polled_at IS NOT NULL
        AND clock_timestamp() < last_polled_at + make_interval(secs => interval_seconds::double precision)) AS too_early
FROM device_authorizations WHERE device_code_hash = $1
FOR UPDATE;

-- name: TouchDeviceAuthorization :exec
UPDATE device_authorizations SET last_polled_at = clock_timestamp(), interval_seconds = $2
WHERE device_code_hash = $1;

-- name: DeleteDeviceAuthorization :exec
DELETE FROM device_authorizations WHERE device_code_hash = $1;

-- An authorization code is issued on a live browser session and names
-- the sign-in that session belongs to, so every session a code opens
-- is one step from a sign-in (garam ADR 0340). A token naming no live
-- browser session, or one of an account being deleted, writes nothing.
-- name: IssueAuthorizationCode :execrows
WITH pruned AS (
    DELETE FROM oauth_authorization_codes WHERE expires_at <= now()
)
INSERT INTO oauth_authorization_codes (code_hash, session_id, client_id, redirect_uri, code_challenge, nonce, scope, expires_at)
SELECT sqlc.arg('code_hash'), coalesce(s.signed_in_from, s.id), sqlc.arg('client_id'), sqlc.arg('redirect_uri'),
       sqlc.arg('code_challenge'), sqlc.arg('nonce'), sqlc.arg('scope'), sqlc.arg('expires_at')
FROM sessions s JOIN users u ON u.grn = s.user_grn
WHERE s.token_hash = sqlc.arg('token_hash') AND s.expires_at > now() AND s.kind = 'browser'
  AND u.deletion_requested_at IS NULL;

-- Spending deletes the code and reads the sign-in it names in one
-- statement, so two token requests racing on one code spend it once.
-- A code whose sign-in has lapsed is spent and answers nothing.
-- name: SpendAuthorizationCode :one
WITH spent AS (
    DELETE FROM oauth_authorization_codes
    WHERE code_hash = $1 AND expires_at > now()
    RETURNING session_id, client_id, redirect_uri, code_challenge, nonce, scope
)
SELECT spent.session_id, spent.client_id, spent.redirect_uri, spent.code_challenge, spent.nonce, spent.scope,
       s.user_grn, s.created_at AS signed_in_at, s.signed_in_by
FROM spent JOIN sessions s ON s.id = spent.session_id
WHERE s.expires_at > now();

-- A web client's session is one more session of the sign-in, ending
-- with it (garam ADR 0340).
-- name: OpenSessionOfSignIn :one
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, signed_in_from, kind)
SELECT sqlc.arg('token_hash'), s.user_grn, sqlc.arg('created_at'), s.expires_at, s.id, sqlc.arg('kind')
FROM sessions s
WHERE s.id = sqlc.arg('sign_in') AND s.expires_at > now()
  -- A chat session is opened from no sign-in that lasts 30 days, as one
  -- made under a longer SESSION_TTL does (ADR-0460).
  AND (sqlc.arg('kind') <> 'chat' OR s.expires_at - s.created_at < interval '30 days')
RETURNING *;

-- Whether each bound of a code has room (garam ADR-0421 decision 10). A
-- known browser's is counted for its address apart from a stranger's, for
-- no client, and up to the whole of the deployment's hour and day.
-- name: EmailCodeHasRoom :one
SELECT ((SELECT count(*) FROM email_codes c WHERE c.count_hash = @count_hash AND c.known = @known AND c.created_at > now() - interval '1 hour') < @per_address_hour::bigint
    AND (SELECT count(*) FROM email_codes c WHERE c.count_hash = @count_hash AND c.known = @known AND c.created_at > now() - interval '1 day') < @per_address_day::bigint
    AND (@client::text = '' OR (
        (SELECT count(*) FROM email_codes c WHERE c.client = @client AND c.created_at > now() - interval '1 hour') < @per_client_hour::bigint
        AND (SELECT count(*) FROM email_codes c WHERE c.client = @client AND c.created_at > now() - interval '1 day') < @per_client_day::bigint))
    AND (@network::text = '' OR (
        (SELECT count(*) FROM email_codes c WHERE c.network = @network AND c.created_at > now() - interval '1 hour') < @per_network_hour::bigint
        AND (SELECT count(*) FROM email_codes c WHERE c.network = @network AND c.created_at > now() - interval '1 day') < @per_network_day::bigint))
    AND (SELECT count(*) FROM email_codes c WHERE c.created_at > now() - interval '1 hour') < @in_all_hour::bigint
    AND (SELECT count(*) FROM email_codes c WHERE c.created_at > now() - interval '1 day') < @in_all_day::bigint)::boolean AS room;

-- name: PruneEmailCodes :exec
DELETE FROM email_codes WHERE flow_hash IN (
    SELECT counted.flow_hash FROM email_codes counted WHERE counted.created_at <= now() - interval '1 day' FOR UPDATE SKIP LOCKED);

-- name: InsertEmailCode :exec
INSERT INTO email_codes (flow_hash, code_hash, address_hash, count_hash, client, network, known, expires_at)
VALUES (@flow_hash, @code_hash, @address_hash, @count_hash, @client, @network, @known, now() + make_interval(secs => @ttl_seconds::double precision));

-- name: AbandonEmailCode :exec
UPDATE email_codes SET spent_at = now() WHERE flow_hash = $1 AND spent_at IS NULL;

-- A try is counted before the code is compared, so of many at once no
-- more than the bound are.
-- name: TryEmailCode :one
UPDATE email_codes SET tries = tries + 1
WHERE flow_hash = @flow_hash AND tries < @max_tries::integer AND spent_at IS NULL AND expires_at > now()
RETURNING address_hash, code_hash;

-- name: GiveBackEmailCodeTry :exec
UPDATE email_codes SET tries = tries - 1 WHERE flow_hash = $1 AND tries > 0;

-- Spends every code of an address and answers whose were still good. The
-- rows are locked in one order, so of two that spend them at once one
-- waits and finds none.
-- name: SpendEmailCodes :many
WITH unspent AS (
    SELECT c.flow_hash FROM email_codes c WHERE c.address_hash = $1 AND c.spent_at IS NULL ORDER BY c.flow_hash FOR UPDATE
)
UPDATE email_codes c SET spent_at = now() FROM unspent WHERE c.flow_hash = unspent.flow_hash
RETURNING c.flow_hash;

-- Holds an account's password until the transaction ends. What ends the
-- account's sessions afterwards is a statement of its own, so it sees one
-- made under the old password while this waited.
-- name: LockPassword :exec
SELECT 1 FROM password_credentials WHERE user_grn = $1 FOR UPDATE;

-- A password replaced by a code ends every sign-in, as ChangePassword
-- ends every other, and no browser stays known for the account.
-- name: ResetPassword :execrows
WITH changed AS (
    UPDATE password_credentials SET verifier = @verifier, updated_at = now()
    WHERE user_grn = @user_grn::text
    RETURNING user_grn
), ended AS (
    DELETE FROM sessions s USING changed WHERE s.user_grn = changed.user_grn
), approvals AS (
    DELETE FROM device_authorizations d USING changed WHERE d.user_grn = changed.user_grn
), previews AS (
    DELETE FROM preview_sessions p USING changed WHERE p.user_grn = changed.user_grn
), forgotten AS (
    DELETE FROM known_browsers k USING changed, user_sign_ins s
    WHERE s.user_grn = changed.user_grn AND k.kind = s.kind AND k.value_hash = s.value_hash
)
INSERT INTO audit_account_events (subject_grn, change)
SELECT user_grn, 'password_reset' FROM changed;

-- A session made by a password holds the verifier that was checked until
-- it is written, and waits for one that is being replaced: it is made
-- under the password there is or not at all. So it does with the way the
-- password was typed for.
-- name: CreateSessionByPassword :execrows
WITH held AS (
    SELECT p.user_grn FROM password_credentials p JOIN user_sign_ins w ON w.user_grn = p.user_grn
    WHERE p.user_grn = @user_grn AND p.verifier = @held AND w.kind = sqlc.arg('signed_in_by')::text FOR SHARE
), pruned AS (
    DELETE FROM sessions WHERE expires_at <= now()
        AND (refresh_expires_at IS NULL OR refresh_expires_at <= now())
)
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, signed_in_by)
SELECT @token_hash, held.user_grn, @created_at, @expires_at, sqlc.arg('signed_in_by')::text FROM held;

-- CreateSessionByPassword for a device session in garam's own app.
-- name: CreateDeviceSessionByPassword :execrows
WITH held AS (
    SELECT p.user_grn FROM password_credentials p JOIN user_sign_ins w ON w.user_grn = p.user_grn
    WHERE p.user_grn = @user_grn AND p.verifier = @held AND w.kind = sqlc.arg('signed_in_by')::text FOR SHARE
), pruned AS (
    DELETE FROM sessions WHERE expires_at <= now()
        AND (refresh_expires_at IS NULL OR refresh_expires_at <= now())
)
INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, kind, name, refresh_hash, refresh_expires_at,
                      cnf_jkt, device_name, last_used_at, authenticated_at, signed_in_by)
SELECT @token_hash, held.user_grn, @created_at, @expires_at, 'cli', sqlc.arg('name'), @refresh_hash,
       @refresh_expires_at, sqlc.arg('cnf_jkt'), sqlc.narg('device_name'), @created_at, @created_at,
       sqlc.arg('signed_in_by')::text FROM held;

-- name: IsKnownBrowser :one
SELECT EXISTS (SELECT 1 FROM known_browsers
    WHERE token_hash = @token_hash AND kind = @kind AND value_hash = @value_hash AND last_used_at > @since);

-- name: PruneKnownBrowsers :exec
DELETE FROM known_browsers WHERE token_hash IN (
    SELECT lapsed.token_hash FROM known_browsers lapsed WHERE lapsed.last_used_at <= $1 FOR UPDATE SKIP LOCKED);

-- name: KeepKnownBrowser :exec
INSERT INTO known_browsers (token_hash, kind, value_hash, last_used_at) VALUES (@token_hash, @kind, @value_hash, now())
ON CONFLICT (token_hash) DO UPDATE
SET kind = EXCLUDED.kind, value_hash = EXCLUDED.value_hash, last_used_at = EXCLUDED.last_used_at;

-- name: PruneChatSignOuts :exec
DELETE FROM chat_sign_outs WHERE (value_hash, session_hash) IN (
    SELECT lapsed.value_hash, lapsed.session_hash FROM chat_sign_outs lapsed
    WHERE lapsed.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- The chat sessions MakeChatSignOut counts the values of, held so that
-- of two asking at once the second counts what the first made.
-- name: LockChatSessionsOfSignIn :exec
SELECT c.id
FROM sessions s JOIN sessions c ON c.signed_in_from = coalesce(s.signed_in_from, s.id)
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND s.kind = 'browser'
    AND c.kind = 'chat' AND c.expires_at > now()
ORDER BY c.id FOR NO KEY UPDATE OF c;

-- One row for each live chat session of the sign-in the token's browser
-- session belongs to (ADR-0460), but none for one that has `most` values
-- live already.
-- name: MakeChatSignOut :execrows
INSERT INTO chat_sign_outs (value_hash, session_hash, user_grn, expires_at)
SELECT @value_hash, c.token_hash, c.user_grn, now() + make_interval(secs => @ttl_seconds::float8)
FROM sessions s JOIN sessions c ON c.signed_in_from = coalesce(s.signed_in_from, s.id)
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND s.kind = 'browser'
    AND c.kind = 'chat' AND c.expires_at > now()
    AND (SELECT count(*) FROM chat_sign_outs o
        WHERE o.session_hash = c.token_hash AND o.expires_at > now()) < @most::bigint;

-- name: SpendChatSignOut :execrows
DELETE FROM chat_sign_outs
WHERE value_hash = @value_hash AND session_hash = @session_hash AND expires_at > now();
