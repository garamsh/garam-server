//! `TestPermissions` over gRPC (ADR-0456): what one person or bot is
//! allowed on one resource, for several actions, by the stored policies
//! and with an unsaved permit or guardrail in force. It is held and
//! recorded as a trial is (ADR-0430), each question a record of its
//! own.

use std::collections::{HashMap, HashSet};

use audit::Tried;
use decision::{BatchSource, Decision, OnePass, PolicySource, Reason};
use grant::{BodyKind, Step, action_for};

use crate::caller::Principal;
use crate::policy_service::{Posed, Question, Service};
use crate::policy_trial::{
    Compiled, Drafted, InForce, Unsaved, context_of, decision_of, required_context, tried_of,
};
use crate::policy_write::org_of;
use crate::proto;
use crate::status::ServiceError;

/// The most actions one request asks of.
pub const MAX_ACTIONS: usize = 20;

const USER: &str = "Iam::User";

/// The context keys an action declares and can be decided without.
fn optional_context(action: &str) -> &'static [&'static str] {
    match action {
        "iam:document.read"
        | "iam:document.comment"
        | "iam:document.write"
        | "iam:document.manage"
        | "iam:document.errand" => &["reach"],
        _ => &[],
    }
}

fn declares(action: &str, key: &str) -> bool {
    required_context(action).contains(&key) || optional_context(action).contains(&key)
}

/// The context one action is asked with. A key another action of the
/// request declares and this one does not is left out, since the schema
/// refuses it; a key none declares stays, and is refused.
fn context_for(
    action: &str,
    asked: &[proto::Action],
    context: &HashMap<String, String>,
) -> HashMap<String, String> {
    context
        .iter()
        .filter(|(key, _)| {
            declares(action, key) || !asked.iter().any(|other| declares(&other.name, key))
        })
        .map(|(key, value)| (key.clone(), value.clone()))
        .collect()
}

/// One side of an answer: what is decided today, what with the draft in
/// force where there is one, and what today's decision rests on.
struct Side {
    now: Tried,
    applied: Option<Tried>,
    rests_on: Vec<String>,
}

impl Side {
    fn pair(&self) -> (Tried, Tried) {
        (self.now, self.applied.unwrap_or(self.now))
    }
}

/// What one action is answered.
struct Answer {
    action: String,
    needs: Vec<String>,
    own: Option<Side>,
    owner: Option<Side>,
}

/// The policies a decision rests on, a faulted one with them.
fn rests_on(decision: &Decision) -> Vec<String> {
    let mut policies: Vec<String> = decision
        .reasons
        .iter()
        .map(|reason| match reason {
            Reason::Policy(policy) | Reason::Error { policy, .. } => policy.to_string(),
        })
        .collect();
    policies.sort();
    policies.dedup();
    policies
}

impl<P: PolicySource + Sync, E: BatchSource + Sync> Service<P, E> {
    pub(crate) async fn test_permissions(
        &self,
        principal: &Principal,
        request: &proto::TestPermissionsRequest,
    ) -> Result<proto::TestPermissionsResponse, ServiceError> {
        let store = self.reachable(principal)?;
        let recorder = self
            .recorder
            .as_ref()
            .ok_or(ServiceError::AuditUnavailable)?;
        let org = org_of(&request.org)?;
        let parties = self
            .readers(
                &org,
                request.writer.as_ref(),
                request.actor.as_ref(),
                &request.askers,
            )
            .await?;
        if request.actions.is_empty() || request.actions.len() > MAX_ACTIONS {
            return Err(ServiceError::Malformed(format!(
                "a test asks 1 to {MAX_ACTIONS} actions"
            )));
        }
        // With a draft the parties hold what saving it asks, and with
        // none what saving a new guardrail asks.
        let tried: Option<Compiled<'_>> = match &request.draft {
            Some(draft) => {
                let draft = Unsaved {
                    kind: draft.kind,
                    text: &draft.text,
                    policy: &draft.policy,
                };
                match self.drafted(store, &org, &parties, draft).await? {
                    Drafted::Refused(problems) => {
                        return Ok(proto::TestPermissionsResponse {
                            problems,
                            answers: Vec::new(),
                        });
                    }
                    Drafted::Compiled(tried) => Some(*tried),
                }
            }
            None => {
                let right = action_for(BodyKind::Guardrail, Step::Create);
                self.holds(&org, &parties, right).await?;
                None
            }
        };
        let subject = request
            .subject
            .as_ref()
            .ok_or(ServiceError::Missing("subject"))?;
        let resource = request
            .resource
            .as_ref()
            .ok_or(ServiceError::Missing("resource"))?;
        self.triable(&org, &parties, subject, resource).await?;
        if let Some(tried) = &tried {
            self.all_readable(store, &org, &parties, tried).await?;
        }
        if subject.r#type == USER
            && request
                .actions
                .iter()
                .any(|action| self.engine.only_through_a_bot(&action.name))
        {
            return Err(ServiceError::TriedWithABot);
        }
        let owner = self.owner_of(&org, subject).await?;

        // Every question is posed before any policy is read, so that
        // none is decided on entities newer than the policies.
        let contexts: Vec<_> = request
            .actions
            .iter()
            .map(|action| {
                context_of(&context_for(
                    &action.name,
                    &request.actions,
                    &request.context,
                ))
            })
            .collect();
        let mut asked = Vec::with_capacity(request.actions.len());
        for (action, context) in request.actions.iter().zip(&contexts) {
            let needs: Vec<String> = required_context(&action.name)
                .iter()
                .filter(|key| request.context.get(**key).is_none_or(String::is_empty))
                .map(|key| (*key).to_owned())
                .collect();
            let posed = if needs.is_empty() {
                let question = Question {
                    subject: Some(subject),
                    action: Some(action),
                    resource: Some(resource),
                    context: Some(context),
                    probe: true,
                    without_permits: false,
                    actor: None,
                    asked_before: "",
                };
                let own = self.pose(&self.entities, principal, question).await?;
                let for_owner = match &owner {
                    Some((owner, bot)) => {
                        let question = Question {
                            subject: Some(owner),
                            actor: Some(bot),
                            ..question
                        };
                        Some(self.pose(&self.entities, principal, question).await?)
                    }
                    None => None,
                };
                Some((own, for_owner))
            } else {
                None
            };
            asked.push((action.name.clone(), needs, posed));
        }

        // The policies are read once, and put together once with the
        // draft in force, so that the answers differ by what is asked
        // and by the draft alone.
        let held = OnePass::new(&self.policies);
        let with_draft = tried.as_ref().map(|tried| InForce {
            held: &held,
            org: &org,
            tried: &tried.policy,
        });
        let in_force = with_draft.as_ref().map(OnePass::new);
        let mut answers = Vec::with_capacity(asked.len());
        for (action, needs, posed) in asked {
            let mut answer = Answer {
                action,
                needs,
                own: None,
                owner: None,
            };
            if let Some((own, for_owner)) = &posed {
                let own = self.side(own, &held, in_force.as_ref()).await?;
                if let Some(posed) = for_owner {
                    let side = self.side(posed, &held, in_force.as_ref()).await?;
                    answer.owner = Some(side).filter(|side| side.pair() != own.pair());
                }
                answer.own = Some(own);
            }
            answers.push(answer);
        }

        // Every record is written before any answer is given.
        let service = principal.sub();
        let replaced = tried.as_ref().and_then(|tried| tried.replaced);
        for answer in &answers {
            let asked = [
                (&answer.own, subject.id.as_str(), None),
                (
                    &answer.owner,
                    owner.as_ref().map_or("", |(owner, _)| owner.id.as_str()),
                    owner.as_ref().map(|(_, bot)| bot.id.as_str()),
                ),
            ];
            for (side, subject, actor) in asked {
                let Some(side) = side else { continue };
                let (now, applied) = side.pair();
                recorder
                    .trial(&audit::Trial {
                        org: org.as_str(),
                        service: &service,
                        asker: parties.doer(),
                        subject,
                        actor,
                        action: &answer.action,
                        resource: &resource.id,
                        replaced,
                        now,
                        applied,
                    })
                    .await
                    .map_err(ServiceError::TrialUnrecorded)?;
            }
        }

        // The policies are told to parties who may all read them.
        let read = "iam:policy.read";
        let names: Option<HashMap<String, String>> = if self.all_hold(&org, &parties, read).await? {
            let asked_of: HashSet<&String> = answers
                .iter()
                .filter_map(|answer| answer.own.as_ref())
                .flat_map(|side| &side.rests_on)
                .collect();
            Some(
                store
                    .list(&org)
                    .await?
                    .into_iter()
                    .filter(|policy| asked_of.contains(&policy.grn))
                    .map(|policy| (policy.grn, policy.name))
                    .collect(),
            )
        } else {
            None
        };
        Ok(proto::TestPermissionsResponse {
            problems: Vec::new(),
            answers: answers
                .into_iter()
                .map(|answer| answer_of(answer, names.as_ref()))
                .collect(),
        })
    }

    /// What one question decides.
    async fn side(
        &self,
        posed: &Posed<'_>,
        held: &impl PolicySource,
        in_force: Option<&impl PolicySource>,
    ) -> Result<Side, ServiceError> {
        let now = self.decide_posed(held, posed).await?;
        let applied = match in_force {
            Some(in_force) => Some(tried_of(&self.decide_posed(in_force, posed).await?)),
            None => None,
        };
        Ok(Side {
            rests_on: rests_on(&now),
            now: tried_of(&now),
            applied,
        })
    }
}

/// An answer as the contract carries it, naming its policies where
/// `names` holds them.
fn answer_of(answer: Answer, names: Option<&HashMap<String, String>>) -> proto::PermissionAnswer {
    let wire =
        |tried: Option<Tried>| tried.map_or(proto::TrialDecision::Unspecified, decision_of) as i32;
    let deciding = names
        .zip(answer.own.as_ref())
        .map(|(names, side)| proto::DecidingPolicies {
            policies: side
                .rests_on
                .iter()
                .map(|id| proto::DecidingPolicy {
                    id: id.clone(),
                    name: names.get(id).cloned().unwrap_or_default(),
                })
                .collect(),
        });
    proto::PermissionAnswer {
        action: answer.action,
        needs: answer.needs,
        now: wire(answer.own.as_ref().map(|side| side.now)),
        applied: wire(answer.own.as_ref().and_then(|side| side.applied)),
        for_owner: answer.owner.map(|side| proto::TrialPair {
            now: wire(Some(side.now)),
            applied: wire(side.applied),
        }),
        deciding,
    }
}
