-- Holds an installation's record for the transaction and answers the
-- database's clock, which decides whether its assertion is timely, and
-- whether the installation's app lists the audience its exchange asks
-- for (ADR-0192 decision 7). An installation that is gone or revoked
-- answers no row. FOR KEY SHARE OF n blocks the organization's deletion
-- from removing it before this commits, and locks no app.
-- name: HoldInstallation :one
SELECT now()::timestamptz AS decided_at,
       sqlc.arg('audience')::text = ANY (a.issuer_audiences) AS listed
FROM installations n
JOIN apps a ON a.grn = n.app_grn
WHERE n.grn = sqlc.arg('grn') AND n.revoked_at IS NULL
FOR KEY SHARE OF n;

-- Holds an installation's record as HoldInstallation does and answers
-- whether its app introspects the tokens of its own audience.
-- name: HoldIntrospector :one
SELECT now()::timestamptz AS decided_at, a.introspects_own AS introspects
FROM installations n
JOIN apps a ON a.grn = n.app_grn
WHERE n.grn = $1 AND n.revoked_at IS NULL
FOR KEY SHARE OF n;

-- Answers whether an organization of this id exists, with the
-- database's clock, for an assertion whose installation has no record.
-- It reads, locks and writes nothing.
-- name: OrganizationHeld :one
SELECT now()::timestamptz AS decided_at,
       EXISTS (SELECT 1 FROM orgs WHERE grn_id(grn) = sqlc.arg('org')::text) AS held;

-- Drops the installation's spent identifiers past their keeping. It is
-- a statement of its own rather than the spend's CTE, which would share
-- the spend's snapshot and still conflict with a row it deletes.
-- name: SweepServiceAssertions :exec
DELETE FROM operator_assertions WHERE operator_grn = $1 AND expires_at <= now();

-- Spends an (installation, jti) in the table the operator exchange
-- spends in. A conflict answers no row: the assertion was spent
-- already, by this replica or another (ADR-0129 item 2).
-- name: SpendServiceAssertion :one
INSERT INTO operator_assertions (operator_grn, jti, expires_at)
VALUES (sqlc.arg('operator_grn'), sqlc.arg('jti'), sqlc.arg('expires_at'))
ON CONFLICT (operator_grn, jti) DO NOTHING
RETURNING jti;
