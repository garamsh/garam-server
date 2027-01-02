use std::sync::atomic::Ordering;

use audit::{NAME_MAX, Outcome, Write, Written, record_write};
use cedar_policy::EntityUid;
use decision::{OrgGrn, OrgPolicies};
use sqlx::postgres::PgRow;
use sqlx::types::Json;
use sqlx::{PgConnection, Postgres, Row, Transaction};

use super::{NewPolicy, PolicyStore, Summary, Version, active_on, owned, summary, versions_on};
use crate::body::{Body, BodyKind, Stored};
use crate::error::Error;
use crate::link_name::reserved;
use crate::permit_right::PermitRight;
use crate::step::{Step, action_for};

/// The kind of a policy, which its first version holds: of the policy
/// whose GRN is `$1`, or of the one the column given names.
macro_rules! kind_sql {
    () => {
        kind_sql!("$1")
    };
    ($grn:literal) => {
        concat!(
            "(SELECT body->>'kind' FROM policy_versions
          WHERE policy_grn = ",
            $grn,
            " AND version = 1)"
        )
    };
}

/// The names a rename moved between, and whether the rule was active
/// before and after a write that can be undone.
type Moved<'a> = (Option<(&'a str, &'a str)>, Option<(bool, bool)>);

/// One write of an organization's policies: the transaction that holds
/// the organization's lock from before the write is decided until it is
/// stored, so nothing it was decided from changes in between (ADR-0473
/// decision 6). A write method stores, records and commits. Dropped
/// without one, it leaves nothing.
#[derive(Debug)]
pub struct OrgWrite {
    pub(super) transaction: Transaction<'static, Postgres>,
    pub(super) org: OrgGrn,
    /// Whether the organization stands: `None` where it was never
    /// written.
    pub(super) stands: Option<bool>,
    pub(super) store: PolicyStore,
}

impl OrgWrite {
    /// The transaction's connection, for what else a write is decided
    /// from.
    pub fn connection(&mut self) -> &mut PgConnection {
        &mut self.transaction
    }

    /// One policy of the organization, without its versions. Its row is
    /// locked too: the release before takes no lock of an organization.
    pub async fn get(&mut self, grn: &str) -> Result<Summary, Error> {
        owned(&self.org, grn)?;
        let row = sqlx::query(summary_sql!(
            "WHERE policies.grn = $1 FOR UPDATE OF policies"
        ))
        .bind(grn)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?
        .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        summary(&row)
    }

    /// Every stored version, oldest first.
    pub async fn versions(&mut self, grn: &str) -> Result<Vec<Version>, Error> {
        versions_on(&mut *self.transaction, &self.org, grn).await
    }

    /// The organization's active policies at their default versions.
    pub async fn active_policies(&mut self) -> Result<OrgPolicies, Error> {
        active_on(&mut *self.transaction, &self.store.parsed, &self.org).await
    }

    async fn commit(self) -> Result<(), Error> {
        self.transaction.commit().await.map_err(Error::Store)
    }

    /// Records a write of `kind` in the transaction that makes it.
    async fn record(
        &mut self,
        policy: &str,
        (kind, step): (BodyKind, Step),
        change: (Outcome, Option<i32>, Option<i32>),
    ) -> Result<(), Error> {
        self.record_named(policy, (kind, step), change, (None, None))
            .await
    }

    /// Makes what this write records the undoing of the record `id`.
    pub fn undoing(&mut self, id: i64) {
        self.store.origin.undoes = Some(id);
    }

    /// [`Self::record`], with what else the write moved.
    async fn record_named(
        &mut self,
        policy: &str,
        (kind, step): (BodyKind, Step),
        change: (Outcome, Option<i32>, Option<i32>),
        moved: Moved<'_>,
    ) -> Result<(), Error> {
        let (outcome, from, to) = change;
        let (renamed, active) = moved;
        let written = record_write(
            &mut self.transaction,
            &self.store.origin,
            &Write {
                org: self.org.as_str(),
                action: action_for(kind, step),
                policy,
                outcome,
                from,
                to,
                renamed,
                active,
            },
        )
        .await
        .map_err(Error::Record)?;
        if written == Written::Omitted {
            self.store.unrecorded.fetch_add(1, Ordering::Relaxed);
            tracing::warn!("a write is made without a record: its organization is not held");
        }
        Ok(())
    }

    /// Stores a policy as a draft holding version 1. Its GRN is under
    /// its organization, so no organization squats another's. A deleted
    /// organization is `NotFound`.
    pub async fn create(mut self, policy: NewPolicy<'_>) -> Result<(), Error> {
        owned(&self.org, policy.grn)?;
        policy.body.check_right(&self.org, policy.created_by)?;
        if self.stands == Some(false) {
            return Err(Error::NotFound(self.org.as_str().to_owned()));
        }
        let inserted = sqlx::query(
            "INSERT INTO policies (grn, org_grn, name, status, default_version)
             VALUES ($1, $2, $3, 'draft', 1)
             ON CONFLICT (grn) DO NOTHING",
        )
        .bind(policy.grn)
        .bind(self.org.as_str())
        .bind(policy.name)
        .execute(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        if inserted.rows_affected() == 0 {
            return Err(Error::AlreadyExists(policy.grn.to_owned()));
        }
        insert_version(
            &mut self.transaction,
            policy.grn,
            1,
            &policy.body,
            policy.created_by,
        )
        .await?;
        self.record(
            policy.grn,
            (policy.body.kind(), Step::Create),
            (Outcome::Created, None, Some(1)),
        )
        .await?;
        self.commit().await
    }

    /// Appends a version and leaves the default where it is. Answers
    /// the new version's number.
    pub async fn append_version(
        mut self,
        grn: &str,
        body: &Body,
        created_by: &str,
    ) -> Result<i32, Error> {
        owned(&self.org, grn)?;
        body.check_right(&self.org, created_by)?;
        // The row lock orders two appends to one policy.
        sqlx::query("SELECT 1 FROM policies WHERE grn = $1 FOR UPDATE")
            .bind(grn)
            .fetch_optional(&mut *self.transaction)
            .await
            .map_err(Error::Store)?
            .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        let first: String = sqlx::query_scalar(
            "SELECT body->>'kind' FROM policy_versions
             WHERE policy_grn = $1 AND version = 1",
        )
        .bind(grn)
        .fetch_one(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        if first != body.kind().tag() {
            return Err(Error::KindChange(grn.to_owned()));
        }
        let version: i32 = sqlx::query_scalar(
            "SELECT max(version) + 1 FROM policy_versions WHERE policy_grn = $1",
        )
        .bind(grn)
        .fetch_one(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        insert_version(&mut self.transaction, grn, version, body, created_by).await?;
        sqlx::query("UPDATE policies SET updated_at = now() WHERE grn = $1")
            .bind(grn)
            .execute(&mut *self.transaction)
            .await
            .map_err(Error::Store)?;
        self.record(
            grn,
            (body.kind(), Step::Append),
            (Outcome::VersionAdded, None, Some(version)),
        )
        .await?;
        self.commit().await?;
        Ok(version)
    }

    /// Moves the default to any stored version, older or newer, but a
    /// `permit` one: making that effective is granting what it says,
    /// which [`OrgWrite::roll_back_permit`] does under a right.
    pub async fn roll_back(self, grn: &str, version: i32) -> Result<(), Error> {
        self.move_default(grn, version, false).await
    }

    /// [`OrgWrite::roll_back`] to any stored version, a `permit`
    /// one too, under the right to write a `permit` on `org`.
    pub async fn roll_back_permit(
        self,
        grn: &str,
        version: i32,
        right: &PermitRight,
    ) -> Result<(), Error> {
        right.check_org(&self.org)?;
        self.move_default(grn, version, true).await
    }

    /// Makes a policy decide, and leaves its default where it is,
    /// unless that default is a `permit` version:
    /// [`OrgWrite::activate_permit`] does that under a right.
    pub async fn activate(self, grn: &str) -> Result<(), Error> {
        self.set_active(grn, false).await
    }

    /// [`OrgWrite::activate`] for a policy whose default is a
    /// `permit` version too, under the right to write a `permit` on
    /// `org`.
    pub async fn activate_permit(self, grn: &str, right: &PermitRight) -> Result<(), Error> {
        right.check_org(&self.org)?;
        self.set_active(grn, true).await
    }

    async fn move_default(mut self, grn: &str, version: i32, permits: bool) -> Result<(), Error> {
        owned(&self.org, grn)?;
        let held =
            sqlx::query("SELECT default_version, status FROM policies WHERE grn = $1 FOR UPDATE")
                .bind(grn)
                .fetch_optional(&mut *self.transaction)
                .await
                .map_err(Error::Store)?;
        let (from, active) = match held {
            None => (None, false),
            Some(row) => (
                Some(row.try_get("default_version").map_err(Error::Store)?),
                row.try_get::<String, _>("status").map_err(Error::Store)? == "active",
            ),
        };
        let moved = sqlx::query(concat!(
            "UPDATE policies SET default_version = $2, updated_at = now()
             WHERE grn = $1
               AND EXISTS (SELECT 1 FROM policy_versions
                           WHERE policy_grn = $1 AND version = $2)
               AND ($3 OR NOT EXISTS (SELECT 1 FROM policy_versions
                                      WHERE policy_grn = $1 AND version = $2
                                        AND body->>'kind' = 'permit'))
             RETURNING ",
            kind_sql!(),
            " AS kind"
        ))
        .bind(grn)
        .bind(version)
        .bind(permits)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        if let Some(row) = moved {
            self.record_named(
                grn,
                (kind_of(grn, &row)?, Step::RollBack),
                (Outcome::RolledBack, from, Some(version)),
                (None, Some((active, active))),
            )
            .await?;
            return self.commit().await;
        }
        let permit: Option<bool> = sqlx::query_scalar(
            "SELECT body->>'kind' = 'permit' FROM policy_versions
             WHERE policy_grn = $1 AND version = $2",
        )
        .bind(grn)
        .bind(version)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        match permit {
            Some(true) => Err(Error::PermitNeedsRight(grn.to_owned())),
            _ => Err(Error::NoSuchVersion {
                policy: grn.to_owned(),
                version,
            }),
        }
    }

    /// [`OrgWrite::activate`] for the access policy of a document the
    /// platform wrote with no writer, a `permit` one too: a share or an
    /// organization's default role is the platform's own, written under
    /// no writer and so under no right (ADR-0373). Any other policy
    /// with a `permit` default needs its right.
    pub async fn activate_document(self, grn: &str) -> Result<(), Error> {
        if !crate::is_document_policy(&self.org, grn) {
            return Err(Error::PermitNeedsRight(grn.to_owned()));
        }
        self.set_active(grn, true).await
    }

    async fn set_active(mut self, grn: &str, permits: bool) -> Result<(), Error> {
        owned(&self.org, grn)?;
        let was: Option<String> =
            sqlx::query_scalar("SELECT status FROM policies WHERE grn = $1 FOR UPDATE")
                .bind(grn)
                .fetch_optional(&mut *self.transaction)
                .await
                .map_err(Error::Store)?;
        let updated = sqlx::query(concat!(
            "UPDATE policies SET status = 'active', updated_at = now()
             WHERE grn = $1
               AND ($2 OR NOT EXISTS (SELECT 1 FROM policy_versions
                                      WHERE policy_grn = $1
                                        AND version = policies.default_version
                                        AND body->>'kind' = 'permit'))
             RETURNING default_version, ",
            kind_sql!(),
            " AS kind"
        ))
        .bind(grn)
        .bind(permits)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        if let Some(row) = updated {
            let default: i32 = row.try_get("default_version").map_err(Error::Store)?;
            self.record_named(
                grn,
                (kind_of(grn, &row)?, Step::Activate),
                (Outcome::Activated, None, Some(default)),
                (None, Some((was.as_deref() == Some("active"), true))),
            )
            .await?;
            return self.commit().await;
        }
        let permit: Option<bool> = sqlx::query_scalar(
            "SELECT policy_versions.body->>'kind' = 'permit' FROM policies
             JOIN policy_versions
               ON policy_versions.policy_grn = policies.grn
              AND policy_versions.version = policies.default_version
             WHERE policies.grn = $1",
        )
        .bind(grn)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        match permit {
            Some(true) => Err(Error::PermitNeedsRight(grn.to_owned())),
            _ => Err(Error::NotFound(grn.to_owned())),
        }
    }

    /// Gives a policy another name. One that holds the name already is
    /// left as it is, with no record.
    pub async fn rename(mut self, grn: &str, name: &str) -> Result<(), Error> {
        owned(&self.org, grn)?;
        let held = sqlx::query(concat!(
            "SELECT name, ",
            kind_sql!(),
            " AS kind FROM policies WHERE grn = $1 FOR UPDATE"
        ))
        .bind(grn)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?
        .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        let before: String = held.try_get("name").map_err(Error::Store)?;
        if before == name {
            return Ok(());
        }
        sqlx::query("UPDATE policies SET name = $2, updated_at = now() WHERE grn = $1")
            .bind(grn)
            .bind(name)
            .execute(&mut *self.transaction)
            .await
            .map_err(Error::Store)?;
        // A name stored before there was a bound is kept up to it, so
        // that its policy can still be renamed.
        let kept: String = before.chars().take(NAME_MAX).collect();
        self.record_named(
            grn,
            (kind_of(grn, &held)?, Step::Rename),
            (Outcome::Renamed, None, None),
            (Some((&kept, name)), None),
        )
        .await?;
        self.commit().await
    }

    /// Makes a policy a draft again, which decides nothing. Its
    /// versions and its default stay. A draft is left as it is, with no
    /// record.
    pub async fn deactivate(mut self, grn: &str) -> Result<(), Error> {
        owned(&self.org, grn)?;
        let held = sqlx::query(concat!(
            "SELECT status, default_version, ",
            kind_sql!(),
            " AS kind FROM policies WHERE grn = $1 FOR UPDATE"
        ))
        .bind(grn)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?
        .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        if held.try_get::<String, _>("status").map_err(Error::Store)? != "active" {
            return Ok(());
        }
        let default: i32 = held.try_get("default_version").map_err(Error::Store)?;
        sqlx::query("UPDATE policies SET status = 'draft', updated_at = now() WHERE grn = $1")
            .bind(grn)
            .execute(&mut *self.transaction)
            .await
            .map_err(Error::Store)?;
        self.record_named(
            grn,
            (kind_of(grn, &held)?, Step::Deactivate),
            (Outcome::Deactivated, Some(default), None),
            (None, Some((true, false))),
        )
        .await?;
        self.commit().await
    }

    /// Retires a policy: it goes with its versions (ADR-0117).
    pub async fn delete(mut self, grn: &str) -> Result<(), Error> {
        owned(&self.org, grn)?;
        let held = sqlx::query(concat!(
            "SELECT ",
            kind_sql!(),
            " AS kind FROM policies WHERE grn = $1 FOR UPDATE"
        ))
        .bind(grn)
        .fetch_optional(&mut *self.transaction)
        .await
        .map_err(Error::Store)?
        .ok_or_else(|| Error::NotFound(grn.to_owned()))?;
        sqlx::query("DELETE FROM policies WHERE grn = $1")
            .bind(grn)
            .execute(&mut *self.transaction)
            .await
            .map_err(Error::Store)?;
        self.record(
            grn,
            (kind_of(grn, &held)?, Step::Remove),
            (Outcome::Removed, None, None),
        )
        .await?;
        self.commit().await
    }

    /// Retires every policy of `org` any version of which names one of
    /// `entities` (`Body::names`), whoever wrote it, and answers their
    /// GRNs in order (ADR-0192 decision 4). With `within`, only a
    /// policy whose identifier opens with it is judged. The policies
    /// that stand are locked while they are read, so a version appended
    /// to one meanwhile is read before it is judged or waits for the
    /// retirement; a policy created meanwhile is neither read nor
    /// blocked, which a second purge takes. Each is recorded as a
    /// removal.
    pub async fn purge(
        mut self,
        entities: &[EntityUid],
        within: Option<&str>,
        spared: &[Summary],
    ) -> Result<Vec<String>, Error> {
        let rows = sqlx::query(concat!(
            "SELECT p.grn, ",
            kind_sql!("p.grn"),
            " AS kind FROM policies p WHERE p.org_grn = $1 ORDER BY p.grn FOR UPDATE"
        ))
        .bind(self.org.as_str())
        .fetch_all(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        // The mark says the platform's change stands for the removal, which
        // it does of what the platform wrote and of nothing else: a rule a
        // person wrote keeps its own line in the access log.
        let part_of_change = self.store.origin.part_of_change;
        let mut purged = Vec::new();
        for row in rows {
            let grn: String = row.try_get("grn").map_err(Error::Store)?;
            let identifier = grn.rsplit('/').next().unwrap_or_default();
            if within.is_some_and(|prefix| !identifier.starts_with(prefix))
                || spared.iter().any(|spared| spared.grn == grn)
            {
                continue;
            }
            let kind = kind_of(&grn, &row)?;
            let versions = sqlx::query("SELECT body FROM policy_versions WHERE policy_grn = $1")
                .bind(&grn)
                .fetch_all(&mut *self.transaction)
                .await
                .map_err(Error::Store)?;
            let mut named = false;
            for version in versions {
                let body: Json<Stored> = version.try_get("body").map_err(Error::Store)?;
                if Body(body.0).names(&grn, entities)? {
                    named = true;
                    break;
                }
            }
            if !named {
                continue;
            }
            sqlx::query("DELETE FROM policies WHERE grn = $1")
                .bind(&grn)
                .execute(&mut *self.transaction)
                .await
                .map_err(Error::Store)?;
            self.store.origin.part_of_change = part_of_change.filter(|_| reserved(&self.org, &grn));
            self.record(&grn, (kind, Step::Remove), (Outcome::Removed, None, None))
                .await?;
            purged.push(grn);
        }
        self.commit().await?;
        Ok(purged)
    }

    /// The guardrails that name one of `entities` and are not on it: a
    /// purge of them takes none in passing (ADR-0473 decision 5). One
    /// under a reserved identifier is the platform's and is not among
    /// them.
    pub async fn naming_forbids(
        &mut self,
        entities: &[EntityUid],
        within: Option<&str>,
    ) -> Result<Vec<Summary>, Error> {
        let rows = sqlx::query(summary_sql!(
            "WHERE policies.org_grn = $1 ORDER BY policies.grn FOR UPDATE OF policies"
        ))
        .bind(self.org.as_str())
        .fetch_all(&mut *self.transaction)
        .await
        .map_err(Error::Store)?;
        let mut naming = Vec::new();
        for row in rows {
            let summary = summary(&row)?;
            let identifier = summary.grn.rsplit('/').next().unwrap_or_default();
            if summary.kind != BodyKind::Guardrail
                || within.is_some_and(|prefix| !identifier.starts_with(prefix))
                || reserved(&self.org, &summary.grn)
            {
                continue;
            }
            let versions =
                sqlx::query("SELECT version, body FROM policy_versions WHERE policy_grn = $1")
                    .bind(&summary.grn)
                    .fetch_all(&mut *self.transaction)
                    .await
                    .map_err(Error::Store)?;
            let (mut named, mut on) = (false, false);
            for version in versions {
                let body: Json<Stored> = version.try_get("body").map_err(Error::Store)?;
                let body = Body(body.0);
                named = named || body.names(&summary.grn, entities)?;
                let number: i32 = version.try_get("version").map_err(Error::Store)?;
                if number == summary.default_version {
                    on = body.is_on(&summary.grn, entities)?;
                }
            }
            if named && !on {
                naming.push(summary);
            }
        }
        Ok(naming)
    }
}

/// The kind of the policy a statement answered with its `kind`.
fn kind_of(grn: &str, row: &PgRow) -> Result<BodyKind, Error> {
    let tag: String = row.try_get("kind").map_err(Error::Store)?;
    BodyKind::from_tag(&tag).ok_or_else(|| Error::StoredBody {
        policy: grn.to_owned(),
        source: "unknown kind".into(),
    })
}

async fn insert_version(
    transaction: &mut Transaction<'_, Postgres>,
    grn: &str,
    version: i32,
    body: &Body,
    created_by: &str,
) -> Result<(), Error> {
    sqlx::query(
        "INSERT INTO policy_versions (policy_grn, version, body, created_by, divided)
         VALUES ($1, $2, $3, $4, true)",
    )
    .bind(grn)
    .bind(version)
    .bind(Json(&body.0))
    .bind(created_by)
    .execute(&mut **transaction)
    .await
    .map_err(Error::Store)?;
    Ok(())
}
