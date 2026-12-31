use decision::OrgGrn;
use sqlx::PgConnection;

use crate::error::Error;

/// The class of the organizations' advisory locks, `iam` in ASCII. The
/// records' own locks take one 64-bit key and no class, so the two never
/// meet.
const CLASS: i32 = 0x0069_616d;

/// Holds the lock of each organization for the rest of the transaction.
/// Whoever changes what a decision on an organization is made from
/// holds it: a write of its policies, and the feed's change of its
/// entities (ADR-0473 decision 6). It is taken before any row.
///
/// The locks are 1024, shared by hash, so that a batch of a thousand
/// organizations does not run the server out of them, and are taken in
/// one order, so that no two wait for each other. Nothing in the
/// transaction waits over 5 seconds for a lock, and a holder that says
/// nothing to the server for 10 is ended by it, which frees the lock.
pub async fn hold_orgs(
    connection: &mut PgConnection,
    orgs: impl IntoIterator<Item = &OrgGrn>,
) -> Result<(), Error> {
    let orgs: Vec<&str> = orgs.into_iter().map(OrgGrn::as_str).collect();
    sqlx::query(
        "SELECT set_config('lock_timeout', '5s', true),
                set_config('idle_in_transaction_session_timeout', '10s', true)",
    )
    .execute(&mut *connection)
    .await
    .map_err(Error::Store)?;
    sqlx::query(
        "SELECT pg_advisory_xact_lock($1, slot)
         FROM (SELECT DISTINCT (hashtextextended(org, 0) & 1023)::int AS slot
               FROM unnest($2::text[]) AS org
               ORDER BY slot OFFSET 0) slots",
    )
    .bind(CLASS)
    .bind(&orgs)
    .execute(&mut *connection)
    .await
    .map_err(Error::Store)?;
    Ok(())
}
