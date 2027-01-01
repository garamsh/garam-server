//! `TryPolicy` over gRPC (ADR-0430): what a permit or a guardrail that
//! is not stored would decide, now and with it in force. It decides with
//! the code every question is decided with, answers only about what the
//! asker can already see, and records the trial before it answers.

use audit::Tried;
use cedar_policy::{Effect, EntityUid, Policy};
use decision::{
    BatchSource, Cause, Decision, EntityRef, Evaluation, OnePass, OrgGrn, OrgPolicies, Outcome,
    PolicySource, Reason, entity_uid,
};
use grant::{
    BodyKind, Checked, Content, Draft, PermitRight, PolicyStore, Step, action_for, check, compiled,
};

use crate::caller::Principal;
use crate::policy_service::{Question, Service};
use crate::policy_write::{RolesOnly, org_of};
use crate::proto;
use crate::status::ServiceError;

const USER: &str = "Iam::User";
const BOT: &str = "Iam::Bot";
const ORG: &str = "Iam::Org";

/// A permit or a guardrail that is not stored, as a request states it.
#[derive(Clone, Copy)]
pub(crate) struct Unsaved<'r> {
    pub(crate) kind: i32,
    pub(crate) text: &'r str,
    pub(crate) policy: &'r str,
}

/// A draft held to the check: what a save would refuse it for, or it
/// compiled.
pub(crate) enum Drafted<'r> {
    Refused(Vec<proto::PolicyProblem>),
    Compiled(Box<Compiled<'r>>),
}

/// A compiled draft, with the text of the policy it would replace.
pub(crate) struct Compiled<'r> {
    pub(crate) policy: Policy,
    pub(crate) current: Option<Policy>,
    pub(crate) replaced: Option<&'r str>,
}

/// A request's context values as a question carries them.
pub(crate) fn context_of<S: std::hash::BuildHasher>(
    values: &std::collections::HashMap<String, String, S>,
) -> prost_types::Struct {
    prost_types::Struct {
        fields: values
            .iter()
            .map(|(key, value)| {
                let value = prost_types::Value {
                    kind: Some(prost_types::value::Kind::StringValue(value.clone())),
                };
                (key.clone(), value)
            })
            .collect(),
    }
}

/// The page a listing lists, from the listing's GRN: the page's id
/// followed by the role it gives, with `-page` between them for the
/// page's own listing.
fn page_of(listing: &str) -> Option<String> {
    let (org, rest) = listing.split_once("/iam/listing/")?;
    let page = ["-view", "-comment", "-edit", "-manage"]
        .iter()
        .find_map(|role| rest.strip_suffix(role))?;
    let page = page.strip_suffix("-page").unwrap_or(page);
    Some(format!("{org}/iam/document/{page}"))
}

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
pub(crate) fn tried_of(decision: &Decision) -> Tried {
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
pub(crate) struct InForce<'a, P> {
    pub(crate) held: &'a P,
    pub(crate) org: &'a OrgGrn,
    pub(crate) tried: &'a Policy,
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
        let draft = Unsaved {
            kind: request.kind,
            text: &request.text,
            policy: &request.policy,
        };
        let tried = match self.drafted(store, &org, writer, draft).await? {
            Drafted::Refused(problems) => {
                return Ok(proto::TryPolicyResponse {
                    problems,
                    ..proto::TryPolicyResponse::default()
                });
            }
            Drafted::Compiled(tried) => *tried,
        };
        let replaced = tried.replaced;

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
        self.triable(&org, writer, subject, resource).await?;
        self.all_readable(store, &org, writer, &tried).await?;
        if subject.r#type == USER && self.engine.only_through_a_bot(&action.name) {
            return Err(ServiceError::TriedWithABot);
        }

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

        let context = context_of(&request.context);
        let owner = self.owner_of(&org, subject).await?;
        let question = Question {
            subject: Some(subject),
            action: Some(action),
            resource: Some(resource),
            context: Some(&context),
            probe: true,
            without_permits: false,
            actor: None,
        };
        // Every side reads the policies once, so that they differ by the
        // tried policy and by who asks alone.
        let held = OnePass::new(&self.policies);
        let in_force = InForce {
            held: &held,
            org: &org,
            tried: &tried.policy,
        };
        let own = self.posed(principal, question, &held, &in_force).await?;
        let for_owner = match &owner {
            Some((owner, bot)) => {
                let question = Question {
                    subject: Some(owner),
                    actor: Some(bot),
                    ..question
                };
                let pair = self.posed(principal, question, &held, &in_force).await?;
                (pair != own).then_some(pair)
            }
            None => None,
        };

        let service = principal.sub();
        let record = |subject, actor, (now, applied)| audit::Trial {
            org: org.as_str(),
            service: &service,
            asker: &writer.id,
            subject,
            actor,
            action: &action.name,
            resource: &resource.id,
            replaced,
            now,
            applied,
        };
        recorder
            .trial(&record(&subject.id, None, own))
            .await
            .map_err(ServiceError::TrialUnrecorded)?;
        if let (Some((owner, bot)), Some(pair)) = (&owner, for_owner) {
            recorder
                .trial(&record(&owner.id, Some(&bot.id), pair))
                .await
                .map_err(ServiceError::TrialUnrecorded)?;
        }
        Ok(proto::TryPolicyResponse {
            now: decision_of(own.0).into(),
            applied: decision_of(own.1).into(),
            for_owner: for_owner.map(|(now, applied)| proto::TrialPair {
                now: decision_of(now).into(),
                applied: decision_of(applied).into(),
            }),
            ..proto::TryPolicyResponse::default()
        })
    }

    /// Holds a draft to the right its save asks and to the check a save
    /// makes, and compiles it.
    pub(crate) async fn drafted<'r>(
        &self,
        store: &PolicyStore,
        org: &OrgGrn,
        writer: &proto::Subject,
        draft: Unsaved<'r>,
    ) -> Result<Drafted<'r>, ServiceError> {
        let kind = match proto::PolicyKind::try_from(draft.kind) {
            Ok(proto::PolicyKind::Guardrail) => BodyKind::Guardrail,
            Ok(proto::PolicyKind::Permit) => BodyKind::Permit,
            _ => {
                return Err(ServiceError::Malformed(
                    "kind is a guardrail or a permit".to_owned(),
                ));
            }
        };
        let replaced = Some(draft.policy).filter(|policy| !policy.is_empty());
        // The right the write would ask, read current.
        let right = match kind {
            BodyKind::Permit => {
                let asker = EntityRef {
                    entity_type: &writer.r#type,
                    id: &writer.id,
                };
                Some(
                    PermitRight::ask(&self.engine, &self.policies, &self.entities, org, asker)
                        .await?,
                )
            }
            _ => {
                let step = if replaced.is_some() {
                    Step::Append
                } else {
                    Step::Create
                };
                self.holds(org, writer, action_for(kind, step)).await?;
                None
            }
        };
        let current = match replaced {
            Some(replaced) => Some(
                self.current_text(store, org, writer, kind, replaced)
                    .await?,
            ),
            None => None,
        };
        let checked = right
            .as_ref()
            .map_or(Checked::Guardrail(org), Checked::Permit);
        let report = check(&self.engine, checked, Draft::Text(draft.text))?;
        if !report.problems.is_empty() {
            return Ok(Drafted::Refused(
                report
                    .problems
                    .into_iter()
                    .map(crate::policy_check::problem_of)
                    .collect(),
            ));
        }
        // A new policy takes an id no stored one holds: a policy's id
        // is one segment, so none holds a `#`.
        let id = replaced.map_or_else(|| format!("{org}#tried"), str::to_owned);
        let policy = compiled(&self.engine, checked, draft.text, &id)?;
        Ok(Drafted::Compiled(Box::new(Compiled {
            policy,
            current,
            replaced,
        })))
    }

    /// Refuses a writer who is not allowed `action` on the
    /// organization. The refusal is not recorded.
    pub(crate) async fn holds(
        &self,
        org: &OrgGrn,
        writer: &proto::Subject,
        action: &'static str,
    ) -> Result<(), ServiceError> {
        if self
            .allowed(None, org, writer, action, (&self.policies, &self.entities))
            .await?
        {
            return Ok(());
        }
        Err(ServiceError::WriterDenied {
            writer: writer.id.clone(),
            action,
        })
    }

    /// Refuses a draft that names, or replaces a text that names, what
    /// the writer may not read.
    pub(crate) async fn all_readable(
        &self,
        store: &PolicyStore,
        org: &OrgGrn,
        writer: &proto::Subject,
        tried: &Compiled<'_>,
    ) -> Result<(), ServiceError> {
        for policy in tried.current.iter().chain([&tried.policy]) {
            for entity in policy.entity_literals() {
                self.readable(store, org, writer, &entity).await?;
            }
        }
        Ok(())
    }

    /// The user a bot is owned by, as the subject of a question the bot
    /// acts in, and the bot as its actor: none for a person or a bot no
    /// user owns.
    pub(crate) async fn owner_of(
        &self,
        org: &OrgGrn,
        subject: &proto::Subject,
    ) -> Result<Option<(proto::Subject, proto::Actor)>, ServiceError> {
        if subject.r#type != BOT {
            return Ok(None);
        }
        let beside = EntityRef {
            entity_type: ORG,
            id: org.as_str(),
        };
        Ok(Self::acts_for(&self.entities, &beside, &subject.id)
            .await?
            .filter(|(r#type, _)| r#type == USER)
            .map(|(r#type, id)| {
                let bot = proto::Actor {
                    r#type: "bot".to_owned(),
                    id: subject.id.clone(),
                    iss: String::new(),
                };
                (proto::Subject { r#type, id }, bot)
            }))
    }

    /// What one question decides today and with the tried policy in force.
    async fn posed(
        &self,
        principal: &Principal,
        question: Question<'_>,
        held: &impl PolicySource,
        in_force: &impl PolicySource,
    ) -> Result<(Tried, Tried), ServiceError> {
        let posed = self.pose(&self.entities, principal, question).await?;
        let now = tried_of(&self.decide_posed(held, &posed).await?);
        let applied = tried_of(&self.decide_posed(in_force, &posed).await?);
        Ok((now, applied))
    }

    /// The default version's text of the policy a trial would replace,
    /// which the asker must be able to read. One it may not read, one
    /// that is not there and one of another kind are answered alike.
    async fn current_text(
        &self,
        store: &PolicyStore,
        org: &OrgGrn,
        asker: &proto::Subject,
        kind: BodyKind,
        replaced: &str,
    ) -> Result<Policy, ServiceError> {
        let read = "iam:policy.read";
        if !self
            .allowed(None, org, asker, read, (&self.policies, &self.entities))
            .await?
            || grant::is_document_policy(org, replaced)
        {
            return Err(ServiceError::NotTriable);
        }
        let held = store
            .list(org)
            .await?
            .into_iter()
            .find(|held| held.grn == replaced && held.kind == kind)
            .ok_or(ServiceError::NotTriable)?;
        let version = store
            .versions(org, replaced)
            .await?
            .into_iter()
            .find(|version| version.version == held.default_version)
            .ok_or(ServiceError::NotTriable)?;
        match version.body.content() {
            Content::Guardrail(text) | Content::Permit(text) => {
                text.parse().map_err(|_| ServiceError::NotTriable)
            }
            Content::RoleLink { .. } => Err(ServiceError::NotTriable),
        }
    }

    /// Refuses an entity a policy names that the asker may not read. One
    /// that belongs to another is read as that one, and one of a kind no
    /// action reads is refused.
    async fn readable(
        &self,
        store: &PolicyStore,
        org: &OrgGrn,
        asker: &proto::Subject,
        entity: &EntityUid,
    ) -> Result<(), ServiceError> {
        if entity.type_name().basename() == "Action" {
            return Ok(());
        }
        let entity_type = entity.type_name().to_string();
        let id = entity.id().unescaped();
        let named = EntityRef {
            entity_type: &entity_type,
            id,
        };
        match entity_type.as_str() {
            USER => {
                let user = proto::Subject {
                    r#type: entity_type.clone(),
                    id: id.to_owned(),
                };
                self.listed(org, asker, &user).await
            }
            "Iam::OrgMembers" => {
                let org_named = EntityRef {
                    entity_type: ORG,
                    id,
                };
                self.seen(org, asker, "iam:org.read", org_named).await
            }
            "Iam::Listing" => {
                let page = page_of(id).ok_or(ServiceError::NotTriable)?;
                let page = EntityRef {
                    entity_type: "Iam::Document",
                    id: &page,
                };
                self.seen(org, asker, "iam:document.read", page).await
            }
            "Iam::Instance" => {
                let installation = self.installation_of(entity, asker).await?;
                let installation = EntityRef {
                    entity_type: "Iam::Installation",
                    id: &installation,
                };
                self.seen(org, asker, "iam:installation.read", installation)
                    .await
            }
            "Iam::Policy" => {
                let held = store.list(org).await?.iter().any(|held| held.grn == id);
                let read = "iam:policy.read";
                if held
                    && self
                        .allowed(None, org, asker, read, (&self.policies, &self.entities))
                        .await?
                {
                    Ok(())
                } else {
                    Err(ServiceError::NotTriable)
                }
            }
            other => {
                let read = read_of(other).ok_or(ServiceError::NotTriable)?;
                self.seen(org, asker, read, named).await
            }
        }
    }

    /// The installation an instance runs for.
    async fn installation_of(
        &self,
        instance: &EntityUid,
        asker: &proto::Subject,
    ) -> Result<String, ServiceError> {
        let asking = entity_uid(EntityRef {
            entity_type: &asker.r#type,
            id: &asker.id,
        })
        .map_err(|_| ServiceError::NotTriable)?;
        let slice = self
            .entities
            .slice(&asking, instance)
            .await
            .map_err(|cause| ServiceError::Decision(decision::Error::EntityRead(cause)))?;
        slice
            .entities
            .ancestors(instance)
            .into_iter()
            .flatten()
            .find(|parent| parent.type_name().basename() == "Installation")
            .map(|parent| parent.id().unescaped().to_owned())
            .ok_or(ServiceError::NotTriable)
    }

    /// Refuses a resource of a kind no action reads, or that is not the
    /// organization's or the asker may not read, all alike.
    pub(crate) async fn triable(
        &self,
        org: &OrgGrn,
        asker: &proto::Subject,
        subject: &proto::Subject,
        resource: &proto::Resource,
    ) -> Result<(), ServiceError> {
        let read = read_of(&resource.r#type).ok_or(ServiceError::NotTriable)?;
        let named = EntityRef {
            entity_type: &resource.r#type,
            id: &resource.id,
        };
        self.seen(org, asker, read, named).await?;
        self.listed(org, asker, subject).await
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
                if self
                    .allowed(None, org, asker, list, (&self.policies, &self.entities))
                    .await?
                    && self
                        .allowed(
                            None,
                            org,
                            subject,
                            member,
                            (&RolesOnly(&self.policies), &self.entities),
                        )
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

    use super::{Tried, page_of, required_context, tried_of};
    use crate::policy_service::ACTED_ACTIONS;

    #[test]
    fn a_listing_is_read_as_its_page() {
        let page = Some("grn:acme/iam/document/plan".to_owned());
        assert_eq!(page_of("grn:acme/iam/listing/plan-view"), page);
        assert_eq!(page_of("grn:acme/iam/listing/plan-page-manage"), page);
        assert_eq!(page_of("grn:acme/iam/listing/plan"), None);
    }

    /// The actions a trial refuses a person for are the ones the system
    /// tier denies a person who names no bot, and the ones whose context
    /// this service sets `acted` of: a change of the system policy or of
    /// the schema breaks this.
    #[test]
    fn what_a_person_does_only_through_a_bot_is_what_says_who_acted() {
        let engine = Engine::load().unwrap();
        let schema = engine.schema();
        let mut through = Vec::new();
        for action in schema.actions() {
            let Some(wire) = engine.manifests().services().iter().find_map(|service| {
                let named = format!("{}:{}", service.name, action.id().unescaped());
                (engine.manifests().action(&named).ok().as_ref() == Some(action)).then_some(named)
            }) else {
                continue;
            };
            let declares = schema.resources_for_action(action).is_some_and(|mut all| {
                let context = match required_context(&wire).first() {
                    Some(key) => serde_json::json!({ "acted": true, *key: "x" }),
                    None => serde_json::json!({ "acted": true }),
                };
                all.next().is_some()
                    && Context::from_json_value(context, Some((schema, action))).is_ok()
            });
            assert_eq!(
                engine.only_through_a_bot(&wire),
                ACTED_ACTIONS.contains(&wire.as_str()),
                "{wire}"
            );
            assert_eq!(declares, ACTED_ACTIONS.contains(&wire.as_str()), "{wire}");
            if engine.only_through_a_bot(&wire) {
                through.push(wire);
            }
        }
        assert_eq!(through.len(), ACTED_ACTIONS.len(), "{through:?}");
    }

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
