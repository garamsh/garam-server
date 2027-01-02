use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use audit::Origin;
use cedar_policy::{EntityUid, PolicyId};
use decision::{Cause, OrgGrn, OrgPolicies, PolicySource};
use entity::hold_orgs;
use sqlx::types::Json;
use sqlx::{PgExecutor, PgPool, Postgres, Row, Transaction};

use crate::body::{Before, Body, BodyKind, Stored, StoredPolicy, before};
use crate::error::Error;
use crate::link_name::reserved;
use crate::parsed::Parsed;

/// The summary query with a trailing clause, as one static string.
macro_rules! summary_sql {
    ($tail:literal) => {
        summary_sql!($tail, "")
    };
    ($tail:literal, $more:literal) => {
        concat!(
            "SELECT policies.grn, policies.name, policies.status,
        policies.default_version, first.body->>'kind' AS kind",
            $more,
            "
     FROM policies
     JOIN policy_versions first
       ON first.policy_grn = policies.grn AND first.version = 1 ",
            $tail
        )
    };
}

mod org_write;

pub use org_write::OrgWrite;

/// Whether a policy decides anything.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Status {
    /// Stored, and evaluated by nothing.
    Draft,
    /// Its default version is composed into decisions.
    Active,
}

/// A policy's first version.
#[derive(Debug, Clone)]
pub struct NewPolicy<'a> {
    /// The policy's GRN.
    pub grn: &'a str,
    /// Its name.
    pub name: &'a str,
    /// What it says.
    pub body: Body,
    /// Who wrote it.
    pub created_by: &'a str,
}

/// One stored version of a policy.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Version {
    /// Its number, from 1.
    pub version: i32,
    /// What it says.
    pub body: Body,
    /// Who wrote it.
    pub created_by: String,
    /// When it was stored, in microseconds since the Unix epoch.
    pub created_at: i64,
}

/// A policy without its versions.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Summary {
    /// The policy's GRN.
    pub grn: String,
    /// Its name.
    pub name: String,
    /// Whether it decides.
    pub status: Status,
    /// The version that decides once it is active.
    pub default_version: i32,
    /// What its versions say.
    pub kind: BodyKind,
}

/// A policy as a list reads it, with what its default version says.
#[derive(Debug, Clone)]
pub struct Listed {
    /// The policy.
    pub summary: Summary,
    /// Its default version's body.
    pub body: Body,
    /// Who wrote its default version.
    pub updated_by: String,
    /// When it or its versions last changed, in microseconds since the
    /// epoch.
    pub updated_at: i64,
}

/// A version with the policy it is of.
#[derive(Debug, Clone)]
pub struct KeptVersion {
    /// The policy.
    pub summary: Summary,
    /// When the policy was created, in microseconds since the epoch.
    pub created_at: i64,
    /// When it or its versions last changed, as `created_at`.
    pub updated_at: i64,
    /// The version.
    pub version: Version,
    /// Whether it was stored since the actions were divided (ADR-0473
    /// decision 18).
    pub divided: bool,
}

/// The policies in the service's own database. Every write goes
/// through [`PolicyStore::begin`] and is recorded in its own
/// transaction, as made by the store's origin (ADR-0148), unless the organization is not held: the write is then
/// made and its record is left out and counted.
#[derive(Debug, Clone)]
pub struct PolicyStore {
    pool: PgPool,
    origin: Origin,
    unrecorded: Arc<AtomicU64>,
    parsed: Arc<Parsed>,
}

impl PolicyStore {
    /// A store over this pool, writing as the policy service itself
    /// with no subject.
    pub fn new(pool: PgPool) -> Self {
        Self {
            pool,
            origin: Origin {
                service: "policy".to_owned(),
                subject: None,
                actor: None,
                askers: Vec::new(),
                part_of_change: None,
                undoes: None,
            },
            unrecorded: Arc::default(),
            parsed: Arc::default(),
        }
    }

    /// How many writes were made without a record since start,
    /// because their organization is not held.
    pub fn unrecorded(&self) -> u64 {
        self.unrecorded.load(Ordering::Relaxed)
    }

    /// This store, writing as `origin`: the calling service and the
    /// subject that asked.
    #[must_use]
    pub fn acting(&self, origin: Origin) -> Self {
        Self {
            pool: self.pool.clone(),
            origin,
            unrecorded: Arc::clone(&self.unrecorded),
            parsed: Arc::clone(&self.parsed),
        }
    }

    /// Takes the organization's lock for one write of its policies, and
    /// for what the write is decided from.
    pub async fn begin(&self, org: &OrgGrn) -> Result<OrgWrite, Error> {
        let mut transaction = self.pool.begin().await.map_err(Error::Store)?;
        hold_orgs(&mut transaction, [org])
            .await
            .map_err(Error::Lock)?;
        let stands = org_stands(&mut transaction, org).await?;
        Ok(OrgWrite {
            transaction,
            org: org.clone(),
            stands,
            store: self.clone(),
        })
    }

    /// One policy of the organization, without its versions.
    pub async fn get(&self, org: &OrgGrn, grn: &str) -> Result<Summary, Error> {
        owned(org, grn)?;
        let row = sqlx::query(summary_sql!("WHERE policies.grn = $1"))
            .bind(grn)
            .fetch_optional(&self.pool)
            .await
            .map_err(Error::Store)?
            .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        summary(&row)
    }

    /// The organization's policies, by GRN.
    pub async fn list(&self, org: &OrgGrn) -> Result<Vec<Summary>, Error> {
        let rows = sqlx::query(summary_sql!(
            "WHERE policies.org_grn = $1 ORDER BY policies.grn"
        ))
        .bind(org.as_str())
        .fetch_all(&self.pool)
        .await
        .map_err(Error::Store)?;
        rows.iter().map(summary).collect()
    }

    /// The organization's policies with their default versions, by GRN.
    pub async fn list_with_bodies(&self, org: &OrgGrn) -> Result<Vec<Listed>, Error> {
        let rows = sqlx::query(summary_sql!(
            "JOIN policy_versions held
               ON held.policy_grn = policies.grn AND held.version = policies.default_version
             WHERE policies.org_grn = $1 ORDER BY policies.grn",
            ", held.body, held.created_by,
              (extract(epoch FROM policies.updated_at) * 1000000)::bigint AS updated_at"
        ))
        .bind(org.as_str())
        .fetch_all(&self.pool)
        .await
        .map_err(Error::Store)?;
        rows.iter()
            .map(|row| {
                let body: Json<Stored> = row.try_get("body").map_err(Error::Store)?;
                Ok(Listed {
                    summary: summary(row)?,
                    body: Body(body.0),
                    updated_by: row.try_get("created_by").map_err(Error::Store)?,
                    updated_at: row.try_get("updated_at").map_err(Error::Store)?,
                })
            })
            .collect()
    }

    /// Whether the organization has an active `permit` or guardrail
    /// beside those whose identifier opens with `except`. It stops at
    /// the first one.
    pub async fn any_decides(&self, org: &OrgGrn, except: Option<&str>) -> Result<bool, Error> {
        sqlx::query_scalar(
            "SELECT EXISTS (
                 SELECT 1 FROM policies
                 JOIN policy_versions first
                   ON first.policy_grn = policies.grn AND first.version = 1
                 WHERE policies.org_grn = $1 AND policies.status = 'active'
                   AND first.body->>'kind' <> 'role_link'
                   AND ($2::text IS NULL OR NOT starts_with(split_part(policies.grn, '/', 4), $2)))",
        )
        .bind(org.as_str())
        .bind(except)
        .fetch_one(&self.pool)
        .await
        .map_err(Error::Store)
    }

    /// The organization's active policies whose default version names
    /// `entity` (`Body::names`), by GRN, but for those under an
    /// identifier reserved to the platform.
    pub async fn naming(
        &self,
        org: &OrgGrn,
        entity: &EntityUid,
    ) -> Result<Vec<(Summary, Body)>, Error> {
        // The text is looked for first, so the policies that hold it
        // nowhere, which are nearly all, are not parsed.
        let rows = sqlx::query(summary_sql!(
            "JOIN policy_versions named
               ON named.policy_grn = policies.grn AND named.version = policies.default_version
             WHERE policies.org_grn = $1 AND policies.status = 'active'
               AND strpos(named.body::text, $2) > 0
             ORDER BY policies.grn",
            ", named.body"
        ))
        .bind(org.as_str())
        .bind(entity.id().unescaped())
        .fetch_all(&self.pool)
        .await
        .map_err(Error::Store)?;
        let mut naming = Vec::new();
        for row in rows {
            let summary = summary(&row)?;
            let body: Json<Stored> = row.try_get("body").map_err(Error::Store)?;
            let body = Body(body.0);
            if !reserved(org, &summary.grn)
                && body.names(&summary.grn, std::slice::from_ref(entity))?
            {
                naming.push((summary, body));
            }
        }
        Ok(naming)
    }

    /// Every stored version, oldest first.
    pub async fn versions(&self, org: &OrgGrn, grn: &str) -> Result<Vec<Version>, Error> {
        versions_on(&self.pool, org, grn).await
    }

    /// Every version of every policy of the organization, by the
    /// policy's GRN and the version's number, `limit` at a time after the
    /// version `after` names.
    pub async fn kept(
        &self,
        org: &OrgGrn,
        after: (&str, i32),
        limit: i64,
    ) -> Result<Vec<KeptVersion>, Error> {
        let rows = sqlx::query(summary_sql!(
            "JOIN policy_versions held ON held.policy_grn = policies.grn
             WHERE policies.org_grn = $1
               AND (policies.grn, held.version) > ($2, $3)
             ORDER BY policies.grn, held.version
             LIMIT $4",
            ", (extract(epoch FROM policies.created_at) * 1000000)::bigint AS policy_created_at,
              (extract(epoch FROM policies.updated_at) * 1000000)::bigint AS updated_at,
              held.version, held.body, held.created_by, held.divided,
              (extract(epoch FROM held.created_at) * 1000000)::bigint AS created_at"
        ))
        .bind(org.as_str())
        .bind(after.0)
        .bind(after.1)
        .bind(limit)
        .fetch_all(&self.pool)
        .await
        .map_err(Error::Store)?;
        rows.iter()
            .map(|row| {
                Ok(KeptVersion {
                    summary: summary(row)?,
                    created_at: row.try_get("policy_created_at").map_err(Error::Store)?,
                    updated_at: row.try_get("updated_at").map_err(Error::Store)?,
                    version: version(row)?,
                    divided: row.try_get("divided").map_err(Error::Store)?,
                })
            })
            .collect()
    }

    /// The organization's active policies at their default versions.
    pub async fn active_policies(&self, org: &OrgGrn) -> Result<OrgPolicies, Error> {
        active_on(&self.pool, &self.parsed, org).await
    }
}

impl PolicySource for PolicyStore {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        self.active_policies(org).await.map_err(Cause::from)
    }
}

fn summary(row: &sqlx::postgres::PgRow) -> Result<Summary, Error> {
    let grn: String = row.try_get("grn").map_err(Error::Store)?;
    let status: String = row.try_get("status").map_err(Error::Store)?;
    let kind: String = row.try_get("kind").map_err(Error::Store)?;
    let unknown = |what: &str| Error::StoredBody {
        policy: grn.clone(),
        source: format!("unknown {what}").into(),
    };
    Ok(Summary {
        name: row.try_get("name").map_err(Error::Store)?,
        status: match status.as_str() {
            "draft" => Status::Draft,
            "active" => Status::Active,
            _ => return Err(unknown("status")),
        },
        default_version: row.try_get("default_version").map_err(Error::Store)?,
        kind: BodyKind::from_tag(&kind).ok_or_else(|| unknown("kind"))?,
        grn: grn.clone(),
    })
}

async fn versions_on(
    connection: impl PgExecutor<'_>,
    org: &OrgGrn,
    grn: &str,
) -> Result<Vec<Version>, Error> {
    owned(org, grn)?;
    let rows = sqlx::query(
        "SELECT version, body, created_by,
                (extract(epoch FROM created_at) * 1000000)::bigint AS created_at
         FROM policy_versions
         WHERE policy_grn = $1 ORDER BY version",
    )
    .bind(grn)
    .fetch_all(connection)
    .await
    .map_err(Error::Store)?;
    rows.iter().map(version).collect()
}

fn version(row: &sqlx::postgres::PgRow) -> Result<Version, Error> {
    let body: Json<Stored> = row.try_get("body").map_err(Error::Store)?;
    Ok(Version {
        version: row.try_get("version").map_err(Error::Store)?,
        body: Body(body.0),
        created_by: row.try_get("created_by").map_err(Error::Store)?,
        created_at: row.try_get("created_at").map_err(Error::Store)?,
    })
}

async fn active_on(
    connection: impl PgExecutor<'_>,
    parsed: &Parsed,
    org: &OrgGrn,
) -> Result<OrgPolicies, Error> {
    let rows = sqlx::query(
        "SELECT policies.grn, policy_versions.body, policy_versions.divided
         FROM policies
         JOIN policy_versions
           ON policy_versions.policy_grn = policies.grn
          AND policy_versions.version = policies.default_version
         WHERE policies.org_grn = $1 AND policies.status = 'active'",
    )
    .bind(org.as_str())
    .fetch_all(connection)
    .await
    .map_err(Error::Store)?;
    let mut stored = Vec::with_capacity(rows.len());
    let mut policies = OrgPolicies::default();
    for row in rows {
        let grn: String = row.try_get("grn").map_err(Error::Store)?;
        let body: Json<Stored> = row.try_get("body").map_err(Error::Store)?;
        let divided: bool = row.try_get("divided").map_err(Error::Store)?;
        let mut body = body.0;
        if !divided {
            match before(&body) {
                Before::Earlier => {
                    policies.earlier.insert(PolicyId::new(&grn));
                }
                Before::Since(since) => body = since,
                Before::Both => {
                    parsed.tell_unread(&grn);
                    policies.earlier.insert(PolicyId::new(&grn));
                    policies.both.insert(PolicyId::new(&grn));
                }
            }
        }
        stored.push((grn, body));
    }
    for policy in parsed.policies(org, stored)? {
        match policy {
            StoredPolicy::Link(link) => policies.links.push(link),
            StoredPolicy::Guardrail(guardrail) => policies.guardrails.push(guardrail),
            StoredPolicy::Permit(permit) => policies.permits.push(permit),
        }
    }
    Ok(policies)
}

/// Whether the organization stands, whose entity is held for the rest
/// of the transaction: `None` where it was never written. An
/// organization's policies leave with its tombstone (migration 000010),
/// which locks the entity and then them, so a write that locks a policy
/// takes the entity first.
async fn org_stands(
    transaction: &mut Transaction<'_, Postgres>,
    org: &OrgGrn,
) -> Result<Option<bool>, Error> {
    sqlx::query_scalar(
        "SELECT document IS NOT NULL FROM entities
         WHERE entity_type = 'Iam::Org' AND entity_id = $1
         FOR SHARE",
    )
    .bind(org.as_str())
    .fetch_optional(&mut **transaction)
    .await
    .map_err(Error::Store)
}

/// Refuses a GRN that is not `grn:<org>/iam/policy/<id>` under this
/// organization, which also keeps a policy's id from the system tier's:
/// those hold no segments.
fn owned(org: &OrgGrn, grn: &str) -> Result<(), Error> {
    if org.owns_policy(grn) {
        return Ok(());
    }
    Err(Error::ForeignPolicy(grn.to_owned()))
}
