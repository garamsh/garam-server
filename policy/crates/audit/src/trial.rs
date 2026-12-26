//! The record of a policy tried without being stored (ADR-0430). Unlike a
//! denial's it is written before the answer is given: a trial that
//! cannot be recorded is not answered.

use sqlx::{PgExecutor, PgPool};

use crate::denial::MAX_FIELD_BYTES;
use crate::error::Error;
use crate::read::RETENTION_DAYS;

/// How many live trial records an organization holds. Past it a trial
/// that matches none is not recorded, and so not answered.
pub const MAX_LIVE_TRIALS: i64 = 10_000;

/// What one side of a trial decided.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Tried {
    /// Allowed.
    Allow,
    /// Denied.
    Deny,
    /// A policy met a condition it could not evaluate.
    Unknown,
}

impl Tried {
    /// The word the record and the contract carry.
    pub const fn tag(self) -> &'static str {
        match self {
            Self::Allow => "allow",
            Self::Deny => "deny",
            Self::Unknown => "unknown",
        }
    }

    pub(crate) fn from_tag(tag: &str) -> Option<Self> {
        [Self::Allow, Self::Deny, Self::Unknown]
            .into_iter()
            .find(|tried| tried.tag() == tag)
    }
}

/// One trial.
#[derive(Debug, Clone, Copy)]
pub struct Trial<'a> {
    /// The organization's GRN.
    pub org: &'a str,
    /// The calling service's `sub`.
    pub service: &'a str,
    /// The GRN of who asked.
    pub asker: &'a str,
    /// The subject's GRN; for a bot, its owner's.
    pub subject: &'a str,
    /// The bot's GRN, where one was asked about.
    pub actor: Option<&'a str>,
    /// The action in its qualified wire form.
    pub action: &'a str,
    /// The resource's GRN.
    pub resource: &'a str,
    /// The GRN of the policy the text would replace, where it would.
    pub replaced: Option<&'a str>,
    /// What is decided today.
    pub now: Tried,
    /// What would be decided with the text in force.
    pub applied: Tried,
}

/// Writes one trial's record, adding to the count of an identical one of
/// this hour.
pub(crate) async fn record(pool: &PgPool, trial: &Trial<'_>) -> Result<(), Error> {
    let fields = [trial.asker, trial.subject, trial.action, trial.resource];
    if fields
        .into_iter()
        .chain(trial.actor)
        .chain(trial.replaced)
        .any(|field| field.len() > MAX_FIELD_BYTES)
    {
        return Err(Error::Unrecordable("a field is too long"));
    }
    let identity = [
        trial.asker,
        trial.subject,
        trial.actor.unwrap_or_default(),
        trial.action,
        trial.resource,
        trial.replaced.unwrap_or_default(),
        trial.now.tag(),
        trial.applied.tag(),
    ]
    .join("\u{1e}");
    if collapse(pool, trial.org, &identity).await? {
        return Ok(());
    }
    let mut transaction = pool.begin().await.map_err(Error::Store)?;
    // The cap is exact, and the organization cannot be deleted between
    // the check and the commit.
    sqlx::query("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))")
        .bind(trial.org)
        .execute(&mut *transaction)
        .await
        .map_err(Error::Store)?;
    let held = sqlx::query_scalar::<_, i32>(
        "SELECT 1 FROM entities
         WHERE entity_type = 'Iam::Org' AND entity_id = $1
           AND document IS NOT NULL
         FOR SHARE",
    )
    .bind(trial.org)
    .fetch_optional(&mut *transaction)
    .await
    .map_err(Error::Store)?;
    if held.is_none() {
        return Err(Error::Unrecordable("no organization is held"));
    }
    if !collapse(&mut *transaction, trial.org, &identity).await? {
        let live: i64 = sqlx::query_scalar(
            "SELECT count(*) FROM audit_trials
             WHERE org_grn = $1 AND last_at > now() - make_interval(days => $2)",
        )
        .bind(trial.org)
        .bind(RETENTION_DAYS)
        .fetch_one(&mut *transaction)
        .await
        .map_err(Error::Store)?;
        if live >= MAX_LIVE_TRIALS {
            return Err(Error::Unrecordable("the organization holds too many"));
        }
        sqlx::query(
            "INSERT INTO audit_trials
                 (org_grn, service, asker, subject, actor, action, resource,
                  replaced, decided_now, decided_applied, identity, bucket)
             VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
                     encode(sha256(convert_to($11, 'UTF8')), 'hex'),
                     floor(extract(epoch FROM now()) / 3600)::bigint)",
        )
        .bind(trial.org)
        .bind(trial.service)
        .bind(trial.asker)
        .bind(trial.subject)
        .bind(trial.actor)
        .bind(trial.action)
        .bind(trial.resource)
        .bind(trial.replaced)
        .bind(trial.now.tag())
        .bind(trial.applied.tag())
        .bind(&identity)
        .execute(&mut *transaction)
        .await
        .map_err(Error::Store)?;
    }
    transaction.commit().await.map_err(Error::Store)
}

/// Adds one to this hour's record of an identical trial.
async fn collapse<'e>(
    executor: impl PgExecutor<'e>,
    org: &str,
    identity: &str,
) -> Result<bool, Error> {
    let matched = sqlx::query(
        "UPDATE audit_trials SET count = count + 1, last_at = now()
         WHERE org_grn = $1
           AND identity = encode(sha256(convert_to($2, 'UTF8')), 'hex')
           AND bucket = floor(extract(epoch FROM now()) / 3600)::bigint",
    )
    .bind(org)
    .bind(identity)
    .execute(executor)
    .await
    .map_err(Error::Store)?;
    Ok(matched.rows_affected() > 0)
}
