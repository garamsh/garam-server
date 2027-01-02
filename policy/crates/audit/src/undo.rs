//! Which rule's writes can be undone (ADR-0473 decision 10). The list
//! and the press ask the one condition here.

use sqlx::postgres::PgRow;
use sqlx::{PgConnection, Row};

use crate::error::Error;

/// What a record of a write says an undoing does.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Reverse {
    /// Make the rule decide nothing again.
    Deactivate,
    /// Make the rule decide again.
    Activate,
    /// Move the default back to this version.
    RollBack(i32),
}

/// Whether an undoing of a record may be asked.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Undoable {
    /// The rule is as the record left it.
    Yes {
        /// The policy's GRN.
        policy: String,
        /// What undoing it does.
        reverse: Reverse,
    },
    /// The record is of nothing that is undone, or is an undoing.
    Never,
    /// The record was undone, by the write told of.
    Already(Later),
    /// The rule was changed since.
    Changed(Later),
    /// The organization holds no such write.
    Unknown,
}

/// The last write of a rule that was changed since, where one is
/// recorded.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Later {
    /// The GRN of who made it.
    pub subject: Option<String>,
    /// The bot that made it for them.
    pub actor: Option<String>,
    /// When, in microseconds since the epoch.
    pub at: Option<i64>,
}

/// A write that is of something undone, and neither an undoing nor
/// undone. A rule an app's install wrote (`install-`) is the
/// platform's, and is not undone. `r` is the record.
const REVERSIBLE: &str = "r.kind = 'write' AND r.part_of_change IS NULL
    AND r.undoes IS NULL AND r.undone_by IS NULL AND r.is_active IS NOT NULL
    AND split_part(r.resource, '/', 4) NOT LIKE 'install-%'
    AND ((r.outcome = 'activated' AND NOT r.was_active)
      OR r.outcome = 'deactivated'
      OR (r.outcome = 'rolled-back' AND r.version_from <> r.version_to))";

/// The rule has no later write, and its default and whether it is
/// active are what `r` says they became.
const AS_LEFT: &str = "NOT EXISTS (
        SELECT 1 FROM audit_records l
        WHERE l.org_grn = r.org_grn AND l.kind = 'write'
          AND l.resource = r.resource AND l.id > r.id)
    AND EXISTS (
        SELECT 1 FROM policies p
        WHERE p.grn = r.resource
          AND p.default_version = coalesce(r.version_to, r.version_from)
          AND (p.status = 'active') = r.is_active)";

/// Of `ids`, those whose undoing may be asked.
pub(crate) async fn undoable_among(
    connection: &mut PgConnection,
    org: &str,
    ids: &[i64],
) -> Result<Vec<i64>, Error> {
    let query = format!(
        "SELECT r.id FROM audit_records r
         WHERE r.org_grn = $1 AND r.id = ANY($2) AND {REVERSIBLE} AND {AS_LEFT}"
    );
    sqlx::query_scalar(sqlx::AssertSqlSafe(query))
        .bind(org)
        .bind(ids)
        .fetch_all(connection)
        .await
        .map_err(Error::Store)
}

/// Whether the undoing of the record `id` may be asked, and what it
/// does.
pub async fn undoable(
    connection: &mut PgConnection,
    org: &str,
    id: i64,
) -> Result<Undoable, Error> {
    let query = format!(
        "SELECT r.resource, r.outcome, r.version_from, r.undone_by,
                ({REVERSIBLE}) IS TRUE AS reversible, ({AS_LEFT}) AS as_left
         FROM audit_records r
         WHERE r.org_grn = $1 AND r.id = $2 AND r.kind = 'write'
           AND r.part_of_change IS NULL"
    );
    let Some(row) = sqlx::query(sqlx::AssertSqlSafe(query))
        .bind(org)
        .bind(id)
        .fetch_optional(&mut *connection)
        .await
        .map_err(Error::Store)?
    else {
        return Ok(Undoable::Unknown);
    };
    if let Some(by) = row
        .try_get::<Option<i64>, _>("undone_by")
        .map_err(Error::Store)?
    {
        return written(connection, org, by).await.map(Undoable::Already);
    }
    if !row.try_get::<bool, _>("reversible").map_err(Error::Store)? {
        return Ok(Undoable::Never);
    }
    let policy: String = row.try_get("resource").map_err(Error::Store)?;
    if !row.try_get::<bool, _>("as_left").map_err(Error::Store)? {
        return later(connection, org, &policy, id).await;
    }
    let outcome: String = row.try_get("outcome").map_err(Error::Store)?;
    let from: Option<i32> = row.try_get("version_from").map_err(Error::Store)?;
    Ok(match reverse_of(&outcome, from) {
        Some(reverse) => Undoable::Yes { policy, reverse },
        None => Undoable::Never,
    })
}

/// What undoing a write does, by what it did and the default it moved
/// from.
#[must_use]
pub fn reverse_of(outcome: &str, version_from: Option<i32>) -> Option<Reverse> {
    match outcome {
        "activated" => Some(Reverse::Deactivate),
        "deactivated" => Some(Reverse::Activate),
        "rolled-back" => version_from.map(Reverse::RollBack),
        _ => None,
    }
}

/// Who made the write `id` and when.
async fn written(connection: &mut PgConnection, org: &str, id: i64) -> Result<Later, Error> {
    let row = sqlx::query(
        "SELECT subject, actor, (extract(epoch FROM first_at) * 1000000)::bigint AS at
         FROM audit_records
         WHERE org_grn = $1 AND kind = 'write' AND id = $2",
    )
    .bind(org)
    .bind(id)
    .fetch_optional(connection)
    .await
    .map_err(Error::Store)?;
    row.as_ref().map_or_else(|| Ok(Later::default()), who_of)
}

fn who_of(row: &PgRow) -> Result<Later, Error> {
    Ok(Later {
        subject: row.try_get("subject").map_err(Error::Store)?,
        actor: row.try_get("actor").map_err(Error::Store)?,
        at: row.try_get("at").map_err(Error::Store)?,
    })
}

async fn later(
    connection: &mut PgConnection,
    org: &str,
    policy: &str,
    id: i64,
) -> Result<Undoable, Error> {
    let row = sqlx::query(
        "SELECT subject, actor, (extract(epoch FROM first_at) * 1000000)::bigint AS at
         FROM audit_records
         WHERE org_grn = $1 AND kind = 'write' AND resource = $2 AND id > $3
         ORDER BY id DESC LIMIT 1",
    )
    .bind(org)
    .bind(policy)
    .bind(id)
    .fetch_optional(connection)
    .await
    .map_err(Error::Store)?;
    row.as_ref()
        .map_or_else(|| Ok(Later::default()), who_of)
        .map(Undoable::Changed)
}
