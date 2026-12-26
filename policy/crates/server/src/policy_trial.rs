//! `TryPolicy` over gRPC (ADR-0430): what a permit or a guardrail that
//! is not stored would decide, now and with it in force. It decides with
//! the code every question is decided with, answers only about what the
//! asker can already see, and records the trial before it answers.

use audit::Tried;
use cedar_policy::{Effect, Policy};
use decision::{
    BatchSource, Cause, Decision, EntityRef, Evaluation, OnePass, OrgGrn, OrgPolicies, Outcome,
    PolicySource, Reason, entity_uid,
};
use grant::{BodyKind, Checked, Draft, PermitRight, Step, action_for, check, compiled};

use crate::caller::Principal;
use crate::policy_service::{Question, Service};
use crate::policy_write::{RolesOnly, org_of};
use crate::proto;
use crate::status::ServiceError;

const USER: &str = "Iam::User";
const BOT: &str = "Iam::Bot";
const ORG: &str = "Iam::Org";

/// The action that reads each kind of resource a trial may name. A kind
/// with none cannot be tried against.
fn read_of(entity_type: &str) -> Option<&'static str> {
    Some(match entity_type {
        ORG => "iam:org.read",
        "Iam::Team" => "iam:group.read",
        "Iam::Project" => "iam:project.read",
        "Iam::Policy" => "iam:policy.read",
        "Iam::Operator" => "iam:operator.read",
        "Iam::Installation" => "iam:installation.read",
        BOT => "iam:bot.read",
        "Iam::Document" => "iam:document.read",
        _ => return None,
    })
}

/// The context keys an action's decision cannot be asked without.
pub(crate) fn required_context(action: &str) -> &'static [&'static str] {
    match action {
        "iam:bot.tool-call" => &["tool"],
        "iam:bot.site-reach" => &["site"],
        "iam:bot.secret-use" => &["secret"],
        _ => &[],
    }
}

/// The word of the contract for one decision.
pub(crate) const fn decision_of(tried: Tried) -> proto::TrialDecision {
    match tried {
        Tried::Allow => proto::TrialDecision::Allow,
        Tried::Deny => proto::TrialDecision::Deny,
        Tried::Unknown => proto::TrialDecision::Unknown,
    }
}

/// A decision as a trial states it. One that met an evaluation fault is
/// not known, whatever it fails closed to.
fn tried_of(decision: &Decision) -> Tried {
    if decision
        .reasons
        .iter()
        .any(|reason| matches!(reason, Reason::Error { .. }))
    {
        return Tried::Unknown;
    }
    match decision.outcome {
        Outcome::Allow => Tried::Allow,
        Outcome::Deny => Tried::Deny,
    }
}

/// An organization's policies with the tried one in force: added, or in
/// place of the policy of its GRN.
struct InForce<'a, P> {
    held: &'a P,
    org: &'a OrgGrn,
    tried: &'a Policy,
}

impl<P: PolicySource + Sync> PolicySource for InForce<'_, P> {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        let mut policies = self.held.active(org).await?;
        if org == self.org {
            let kept = |policy: &Policy| policy.id() != self.tried.id();
            policies.guardrails.retain(kept);
            policies.permits.retain(kept);
            match self.tried.effect() {
                Effect::Forbid => policies.guardrails.push(self.tried.clone()),
                Effect::Permit => policies.permits.push(self.tried.clone()),
            }
        }
        Ok(policies)
    }
}

impl<P: PolicySource + Sync, E: BatchSource + Sync> Service<P, E> {
    pub(crate) async fn try_policy(
        &self,
        principal: &Principal,
        request: &proto::TryPolicyRequest,
    ) -> Result<proto::TryPolicyResponse, ServiceError> {
        let store = self.reachable(principal)?;
        let recorder = self
            .recorder
            .as_ref()
            .ok_or(ServiceError::AuditUnavailable)?;
        let org = org_of(&request.org)?;
        let writer = request.writer.as_ref().ok_or(ServiceError::NoWriter)?;
        let kind = match proto::PolicyKind::try_from(request.kind) {
            Ok(proto::PolicyKind::Guardrail) => BodyKind::Guardrail,
            Ok(proto::PolicyKind::Permit) => BodyKind::Permit,
            _ => {
                return Err(ServiceError::Malformed(
                    "kind is a guardrail or a permit".to_owned(),
                ));
            }
        };
        let replaced = Some(request.policy.as_str()).filter(|policy| !policy.is_empty());
        // The right the write would ask, read current.
        let asker = EntityRef {
            entity_type: &writer.r#type,
            id: &writer.id,
        };
        let right = match kind {
            BodyKind::Permit => Some(
                PermitRight::ask(&self.engine, &self.policies, &self.entities, &org, asker).await?,
            ),
            _ => {
                let step = if replaced.is_some() {
                    Step::Append
                } else {
                    Step::Create
                };
                let action = action_for(kind, step);
                if !self
                    .allowed(None, &org, writer, action, &self.policies)
                    .await?
                {
                    return Err(ServiceError::WriterDenied {
                        writer: writer.id.clone(),
                        action,
                    });
                }
                None
            }
        };
        if let Some(replaced) = replaced
            && (grant::is_document_policy(&org, replaced)
                || !store
                    .list(&org)
                    .await?
                    .iter()
                    .any(|held| held.grn == replaced && held.kind == kind))
        {
            return Err(ServiceError::NotTriable);
        }
        let checked = right
            .as_ref()
            .map_or(Checked::Guardrail(&org), Checked::Permit);
        let report = check(&self.engine, checked, Draft::Text(&request.text))?;
        if !report.problems.is_empty() {
            return Ok(proto::TryPolicyResponse {
                problems: report
                    .problems
                    .into_iter()
                    .map(crate::policy_check::problem_of)
                    .collect(),
                ..proto::TryPolicyResponse::default()
            });
        }
        // A new policy takes an id no stored one holds: a policy's id is
        // one segment, so none holds a `#`.
        let id = replaced.map_or_else(|| format!("{org}#tried"), str::to_owned);
        let tried = compiled(&self.engine, checked, &request.text, &id)?;

        let subject = request
            .subject
            .as_ref()
            .ok_or(ServiceError::Missing("subject"))?;
        let action = request
            .action
            .as_ref()
            .ok_or(ServiceError::Missing("action"))?;
        let resource = request
            .resource
            .as_ref()
            .ok_or(ServiceError::Missing("resource"))?;
        let read = read_of(&resource.r#type).ok_or(ServiceError::NotTriable)?;
        let named = EntityRef {
            entity_type: &resource.r#type,
            id: &resource.id,
        };
        self.seen(&org, writer, read, named).await?;
        self.listed(&org, writer, subject).await?;

        let needs: Vec<String> = required_context(&action.name)
            .iter()
            .filter(|key| request.context.get(**key).is_none_or(String::is_empty))
            .map(|key| (*key).to_owned())
            .collect();
        if !needs.is_empty() {
            return Ok(proto::TryPolicyResponse {
                needs,
                ..proto::TryPolicyResponse::default()
            });
        }

        // A bot is asked about as it asks: its owner the subject, itself
        // the actor (ADR-0362 decision 6).
        let bot = (subject.r#type == BOT).then(|| proto::Actor {
            r#type: "bot".to_owned(),
            id: subject.id.clone(),
            iss: String::new(),
        });
        let asking = match &bot {
            Some(bot) => {
                let beside = EntityRef {
                    entity_type: ORG,
                    id: org.as_str(),
                };
                let (r#type, id) = Self::acts_for(&self.entities, &beside, &bot.id)
                    .await?
                    .ok_or(ServiceError::NotTriable)?;
                proto::Subject {
                    r#type,
                    id,
                    ..proto::Subject::default()
                }
            }
            None => subject.clone(),
        };
        let context = prost_types::Struct {
            fields: request
                .context
                .iter()
                .map(|(key, value)| {
                    let value = prost_types::Value {
                        kind: Some(prost_types::value::Kind::StringValue(value.clone())),
                    };
                    (key.clone(), value)
                })
                .collect(),
        };
        let question = Question {
            subject: Some(&asking),
            action: Some(action),
            resource: Some(resource),
            context: Some(&context),
            probe: true,
            without_permits: false,
            actor: bot.as_ref(),
        };
        let posed = self.pose(&self.entities, principal, question).await?;
        // Both sides read the policies once, so that they differ by the
        // tried policy alone.
        let held = OnePass::new(&self.policies);
        let now = tried_of(&self.decide_posed(&held, &posed).await?);
        let in_force = InForce {
            held: &held,
            org: &org,
            tried: &tried,
        };
        let applied = tried_of(&self.decide_posed(&in_force, &posed).await?);

        recorder
            .trial(&audit::Trial {
                org: org.as_str(),
                service: &principal.sub(),
                asker: &writer.id,
                subject: &asking.id,
                actor: bot.as_ref().map(|bot| bot.id.as_str()),
                action: &action.name,
                resource: &resource.id,
                replaced,
                now,
                applied,
            })
            .await
            .map_err(ServiceError::TrialUnrecorded)?;
        Ok(proto::TryPolicyResponse {
            now: decision_of(now).into(),
            applied: decision_of(applied).into(),
            ..proto::TryPolicyResponse::default()
        })
    }

    /// Refuses a resource that is not the organization's, or that the
    /// asker may not read now. Neither is told from one that is not
    /// there.
    async fn seen(
        &self,
        org: &OrgGrn,
        asker: &proto::Subject,
        read: &str,
        resource: EntityRef<'_>,
    ) -> Result<(), ServiceError> {
        let uid = |entity| entity_uid(entity).map_err(|_| ServiceError::NotTriable);
        let asking = EntityRef {
            entity_type: &asker.r#type,
            id: &asker.id,
        };
        let slice = self
            .entities
            .slice(&uid(asking)?, &uid(resource)?)
            .await
            .map_err(|cause| ServiceError::Decision(decision::Error::EntityRead(cause)))?;
        if slice.org.as_ref() != Some(org) {
            return Err(ServiceError::NotTriable);
        }
        let asked = Evaluation {
            subject: asking,
            action: read,
            resource,
            context: serde_json::json!({}),
        };
        let decision = self
            .engine
            .evaluate(&self.policies, &self.entities, &asked)
            .await?;
        match decision.outcome {
            Outcome::Allow => Ok(()),
            Outcome::Deny => Err(ServiceError::NotTriable),
        }
    }

    /// Refuses a subject that is not a member or a bot of the
    /// organization, or that the asker may not list.
    async fn listed(
        &self,
        org: &OrgGrn,
        asker: &proto::Subject,
        subject: &proto::Subject,
    ) -> Result<(), ServiceError> {
        match subject.r#type.as_str() {
            USER => {
                let list = "iam:org.member-list";
                let member = "iam:org.read";
                // Membership is the role links' alone, so that no
                // guardrail hides a member.
                if self.allowed(None, org, asker, list, &self.policies).await?
                    && self
                        .allowed(None, org, subject, member, &RolesOnly(&self.policies))
                        .await?
                {
                    Ok(())
                } else {
                    Err(ServiceError::NotTriable)
                }
            }
            BOT => {
                let bot = EntityRef {
                    entity_type: BOT,
                    id: &subject.id,
                };
                self.seen(org, asker, "iam:bot.read", bot).await
            }
            _ => Err(ServiceError::NotTriable),
        }
    }
}

#[cfg(test)]
mod tests {
    use cedar_policy::{Context, EntityId, EntityUid, PolicyId, Request};
    use decision::{Decision, Engine, Outcome, Reason};

    use super::{Tried, required_context, tried_of};

    #[test]
    fn a_decision_that_met_a_fault_is_not_known() {
        let fault = Decision {
            outcome: Outcome::Deny,
            reasons: vec![Reason::Error {
                policy: PolicyId::new("broken"),
                message: "no such attribute".to_owned(),
            }],
        };
        assert_eq!(tried_of(&fault), Tried::Unknown);
    }

    /// Every action of the schema that cannot be asked with no context
    /// is one [`required_context`] names a key of, so a trial never
    /// shows a missing value as a refusal.
    #[test]
    fn every_action_that_needs_a_value_names_it() {
        let engine = Engine::load().unwrap();
        let schema = engine.schema();
        let mut asked = 0;
        for action in schema.actions() {
            let some = |kind: &cedar_policy::EntityTypeName| {
                EntityUid::from_type_name_and_id(kind.clone(), EntityId::new("x"))
            };
            let Some(mut principals) = schema.principals_for_action(action) else {
                continue;
            };
            let Some(mut resources) = schema.resources_for_action(action) else {
                continue;
            };
            let (Some(principal), Some(resource)) = (principals.next(), resources.next()) else {
                continue;
            };
            let bare = Request::new(
                some(principal),
                action.clone(),
                some(resource),
                Context::empty(),
                Some(schema),
            );
            let wire = engine.manifests().services().iter().find_map(|service| {
                let named = format!("{}:{}", service.name, action.id().unescaped());
                (engine.manifests().action(&named).ok().as_ref() == Some(action)).then_some(named)
            });
            let Some(wire) = wire else { continue };
            asked += 1;
            if bare.is_err() {
                assert!(!required_context(&wire).is_empty(), "{wire} needs a value");
            }
            if !required_context(&wire).is_empty() {
                assert!(bare.is_err(), "{wire} asks with no value");
            }
        }
        assert!(asked > 20, "{asked} actions were asked");
    }
}
