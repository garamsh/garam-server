use decision::OrgGrn;
use sqlx::PgConnection;

use super::EntityStore;
use crate::error::Error;

/// Up to which of its numbers the service was told of `org`'s changes of
/// who is in what, and 0 where it never was (ADR-0473 decision 7). Every
/// change up to it is stored, so a transaction reads it before what it
/// decides from.
pub async fn carried_on(connection: &mut PgConnection, org: &OrgGrn) -> Result<i64, Error> {
    sqlx::query_scalar("SELECT COALESCE((SELECT number FROM org_carried WHERE org_grn = $1), 0)")
        .bind(org.as_str())
        .fetch_one(connection)
        .await
        .map_err(Error::Store)
}

impl EntityStore {
    /// Keeps the number of each organization that is over the one it
    /// has, and answers those that have a higher one, with it. It holds no
    /// organization's lock: a write that began before is refused as
    /// behind, and is asked for again.
    pub async fn record_carried(
        &self,
        orgs: &[(OrgGrn, i64)],
    ) -> Result<Vec<(String, i64)>, Error> {
        let (names, numbers): (Vec<&str>, Vec<i64>) = orgs
            .iter()
            .map(|(org, number)| (org.as_str(), *number))
            .unzip();
        // Rows are taken in one order, so that two calls do not wait for
        // each other.
        sqlx::query_as(
            "WITH told AS (
                 SELECT org, max(number) AS number
                 FROM unnest($1::text[], $2::bigint[]) AS told (org, number) GROUP BY org
             ), kept AS (
                 INSERT INTO org_carried AS held (org_grn, number)
                 SELECT org, number FROM told ORDER BY org
                 ON CONFLICT (org_grn) DO UPDATE
                 SET number = GREATEST(held.number, EXCLUDED.number)
                 RETURNING org_grn, number
             )
             SELECT kept.org_grn, kept.number FROM kept JOIN told ON told.org = kept.org_grn
             WHERE kept.number > told.number ORDER BY kept.org_grn",
        )
        .bind(&names)
        .bind(&numbers)
        .fetch_all(&self.pool)
        .await
        .map_err(Error::Store)
    }
}
