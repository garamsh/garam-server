use sqlx::{Postgres, Transaction};

use crate::error::Error;

/// Who made a write: the calling service's `sub`, the subject that
/// asked it, which a write the platform makes as itself has not, and
/// the bot that made it for that subject.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Origin {
    /// The calling service's `sub`.
    pub service: String,
    /// The subject's GRN, where the call named one.
    pub subject: Option<String>,
    /// The bot's GRN, where one made the write for the subject.
    pub actor: Option<String>,
    /// The GRNs of who asked the bot, 20 at the most.
    pub askers: Vec<String>,
    /// The number of the change the platform records itself, where the
    /// write is part of one. The access log leaves such a write out.
    pub part_of_change: Option<i64>,
    /// The record this write undoes, which the write's record is tied
    /// to.
    pub undoes: Option<i64>,
}

/// What a write did to its policy.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Outcome {
    /// A policy and its first version were stored.
    Created,
    /// A version was appended.
    VersionAdded,
    /// The policy was made to decide.
    Activated,
    /// The default moved to another version.
    RolledBack,
    /// The policy was given another name.
    Renamed,
    /// The policy was made to decide nothing.
    Deactivated,
    /// The policy and its versions went.
    Removed,
}

impl Outcome {
    /// The word the record and the contract carry.
    pub const fn tag(self) -> &'static str {
        match self {
            Self::Created => "created",
            Self::VersionAdded => "version-added",
            Self::Activated => "activated",
            Self::RolledBack => "rolled-back",
            Self::Renamed => "renamed",
            Self::Deactivated => "deactivated",
            Self::Removed => "removed",
        }
    }
}

/// One write of a policy.
#[derive(Debug, Clone, Copy)]
pub struct Write<'a> {
    /// The organization's GRN.
    pub org: &'a str,
    /// The action in its qualified wire form.
    pub action: &'a str,
    /// The policy's GRN.
    pub policy: &'a str,
    /// What the write did.
    pub outcome: Outcome,
    /// The default version before, where a write moved it.
    pub from: Option<i32>,
    /// The version written, or moved to.
    pub to: Option<i32>,
    /// The names before and after, on a rename alone. Each is at most
    /// [`NAME_MAX`] characters.
    pub renamed: Option<(&'a str, &'a str)>,
    /// Whether the policy was active before and after, on a write that
    /// is undone.
    pub active: Option<(bool, bool)>,
}

/// The most characters of a policy's name, which a rename may give and
/// a record keeps.
pub const NAME_MAX: usize = 100;

/// What became of a write's record.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Written {
    /// The record was added.
    Recorded,
    /// The organization is not held, or its tombstone is in: the
    /// record was not added, because nothing would ever remove it.
    /// The write itself stands.
    Omitted,
}

/// Records a write in the transaction that makes it, so a write that
/// cannot be recorded is not made. The organization's entity row is
/// locked for the rest of the transaction, so its tombstone cannot
/// land between the check and the commit and leave the record behind;
/// where the organization is not held, no record is added.
pub async fn record_write(
    transaction: &mut Transaction<'_, Postgres>,
    origin: &Origin,
    write: &Write<'_>,
) -> Result<Written, Error> {
    let held = sqlx::query_scalar::<_, i32>(
        "SELECT 1 FROM entities
         WHERE entity_type = 'Iam::Org' AND entity_id = $1
           AND document IS NOT NULL
         FOR SHARE",
    )
    .bind(write.org)
    .fetch_optional(&mut **transaction)
    .await
    .map_err(Error::Store)?;
    if held.is_none() {
        return Ok(Written::Omitted);
    }
    let id = sqlx::query_scalar::<_, i64>(
        "INSERT INTO audit_records
             (org_grn, kind, service, subject, action, resource, outcome,
              policy_ids, version_from, version_to, name_from, name_to,
              actor, askers, part_of_change, was_active, is_active, undoes)
         VALUES ($1, 'write', $2, $3, $4, $5, $6, ARRAY[$5], $7, $8, $9, $10,
                 $11, $12, $13, $14, $15, $16)
         RETURNING id",
    )
    .bind(write.org)
    .bind(&origin.service)
    .bind(origin.subject.as_deref())
    .bind(write.action)
    .bind(write.policy)
    .bind(write.outcome.tag())
    .bind(write.from)
    .bind(write.to)
    .bind(write.renamed.map(|(from, _)| from))
    .bind(write.renamed.map(|(_, to)| to))
    .bind(origin.actor.as_deref())
    .bind(&origin.askers)
    .bind(origin.part_of_change)
    .bind(write.active.map(|(was, _)| was))
    .bind(write.active.map(|(_, is)| is))
    .bind(origin.undoes)
    .fetch_one(&mut **transaction)
    .await
    .map_err(Error::Store)?;
    if let Some(undone) = origin.undoes {
        sqlx::query("UPDATE audit_records SET undone_by = $3 WHERE org_grn = $1 AND id = $2")
            .bind(write.org)
            .bind(undone)
            .bind(id)
            .execute(&mut **transaction)
            .await
            .map_err(Error::Store)?;
    }
    Ok(Written::Recorded)
}
