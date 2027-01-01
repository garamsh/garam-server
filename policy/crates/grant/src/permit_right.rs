use decision::{
    Cause, Decision, Engine, EntityRef, EntitySource, Evaluation, Gathered, OrgGrn, OrgPolicies,
    Outcome, PolicySource,
};

use crate::error::Error;

/// The right to write a `permit` for an organization: the answer of an
/// evaluation of `iam:permit.write` on its `Org` for one writer
/// (ADR-0144 item 7). Only [`PermitRight::ask`] makes one, and only on
/// an allow, so a [`Body`](crate::Body) holding a `permit` was made by
/// a writer the engine allowed.
#[derive(Debug)]
pub struct PermitRight {
    org: OrgGrn,
    writer: String,
}

impl PermitRight {
    /// A right no evaluation gave, for a test of what takes one.
    #[cfg(test)]
    pub(crate) fn assumed(org: OrgGrn) -> Self {
        Self {
            org,
            writer: "grn:acme/iam/user/owen".to_owned(),
        }
    }

    /// Evaluates `iam:permit.write` on `org`'s `Org` for `writer`, a
    /// user or a bot, against the system tier, the organization's
    /// role links and `forbid` guardrails and its entities. Its
    /// `permit`s are left out, so the right comes from the role alone:
    /// no `permit` confers it, and a guardrail can take it away.
    pub async fn ask<P: PolicySource + Sync, E: EntitySource>(
        engine: &Engine,
        policies: &P,
        entities: &E,
        org: &OrgGrn,
        writer: EntityRef<'_>,
    ) -> Result<Self, Error> {
        Self::ask_each(engine, policies, entities, org, writer.id, &[writer]).await
    }

    /// [`Self::ask`] for the writer named by GRN, evaluated for each of
    /// `asked`, one of whom denied refuses it by their own GRN. Nobody
    /// to ask gives no right.
    pub async fn ask_each<P: PolicySource + Sync, E: EntitySource>(
        engine: &Engine,
        policies: &P,
        entities: &E,
        org: &OrgGrn,
        writer: &str,
        asked: &[EntityRef<'_>],
    ) -> Result<Self, Error> {
        if asked.is_empty() {
            return Err(Error::PermitRight);
        }
        for &subject in asked {
            let asked = Evaluation {
                subject,
                action: "iam:permit.write",
                resource: EntityRef {
                    entity_type: "Iam::Org",
                    id: org.as_str(),
                },
                context: serde_json::json!({}),
            };
            let gathered = engine
                .gather(entities, &asked)
                .await
                .map_err(Error::PermitEvaluation)?;
            let decision = judge_without_permits(engine, policies, &gathered)
                .await
                .map_err(Error::PermitEvaluation)?;
            if decision.outcome == Outcome::Deny {
                return Err(Error::PermitDenied {
                    writer: subject.id.to_owned(),
                    decision,
                });
            }
        }
        Ok(Self {
            org: org.clone(),
            writer: writer.to_owned(),
        })
    }

    /// Refuses an organization other than the one the right was given
    /// on.
    pub(crate) fn check_org(&self, org: &OrgGrn) -> Result<(), Error> {
        if &self.org == org {
            return Ok(());
        }
        Err(Error::PermitRight)
    }

    /// The organization the right was given on.
    pub(crate) fn org(&self) -> &OrgGrn {
        &self.org
    }

    /// The writer's GRN.
    pub(crate) fn writer(&self) -> &str {
        &self.writer
    }
}

/// Decides `gathered` as the right to write a `permit` is decided
/// (ADR-0175): against the system tier, the organization's role links
/// and `forbid` guardrails and its entities, with its `permit`s left
/// out. Both [`PermitRight::ask`] and a question asked without
/// permits answer through it.
pub async fn judge_without_permits<P: PolicySource + Sync>(
    engine: &Engine,
    policies: &P,
    gathered: &Gathered,
) -> Result<Decision, decision::Error> {
    engine.judge(&WithoutPermits(policies), gathered).await
}

/// An organization's policies as the right is asked of: no `permit`.
struct WithoutPermits<'a, P>(&'a P);

impl<P: PolicySource + Sync> PolicySource for WithoutPermits<'_, P> {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        let policies = self.0.active(org).await?;
        Ok(OrgPolicies {
            permits: Vec::new(),
            ..policies
        })
    }
}
