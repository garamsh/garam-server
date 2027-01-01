//! `CheckPolicy` over gRPC (ADR-0427): what a write would say of a
//! permit or a guardrail, and the policy as choices. It stores nothing,
//! and records neither a write nor a denial.

use decision::{EntityRef, EntitySource, PolicySource};
use grant::{
    Checked, Choices, Condition, Draft, Named, PermitRight, Problem, Report, Target, check,
};

use crate::caller::Principal;
use crate::policy_service::Service;
use crate::policy_write::org_of;
use crate::proto;
use crate::status::ServiceError;

impl<P: PolicySource + Sync, E: EntitySource> Service<P, E> {
    pub(crate) async fn check_policy(
        &self,
        principal: &Principal,
        request: &proto::CheckPolicyRequest,
    ) -> Result<proto::CheckPolicyResponse, ServiceError> {
        use proto::check_policy_request::Draft as Wire;
        self.reachable(principal)?;
        let org = org_of(&request.org)?;
        let writer = request.writer.as_ref().ok_or(ServiceError::NoWriter)?;
        let choices;
        let draft = match request
            .draft
            .as_ref()
            .ok_or(ServiceError::Missing("draft"))?
        {
            Wire::Text(text) => Draft::Text(text),
            Wire::Choices(wire) => {
                choices = choices_of(wire)?;
                Draft::Choices(&choices)
            }
        };
        // The right the kind's write asks, read current (ADR-0427
        // item 1).
        let report = match proto::PolicyKind::try_from(request.kind) {
            Ok(proto::PolicyKind::Guardrail) => {
                let action = "iam:policy.create";
                if !self
                    .allowed(None, &org, writer, action, (&self.policies, &self.entities))
                    .await?
                {
                    return Err(ServiceError::WriterDenied {
                        writer: writer.id.clone(),
                        action,
                    });
                }
                check(&self.engine, Checked::Guardrail(&org), draft)?
            }
            Ok(proto::PolicyKind::Permit) => {
                let subject = EntityRef {
                    entity_type: &writer.r#type,
                    id: &writer.id,
                };
                let right =
                    PermitRight::ask(&self.engine, &self.policies, &self.entities, &org, subject)
                        .await?;
                check(&self.engine, Checked::Permit(&right), draft)?
            }
            _ => {
                return Err(ServiceError::Malformed(
                    "kind is a guardrail or a permit".to_owned(),
                ));
            }
        };
        Ok(response_of(report))
    }
}

fn choices_of(wire: &proto::PolicyChoices) -> Result<Choices, ServiceError> {
    let targets =
        |wire: &[proto::PolicyTarget]| wire.iter().map(target_of).collect::<Result<Vec<_>, _>>();
    Ok(Choices {
        who: targets(&wire.who)?,
        actions: wire.actions.clone(),
        r#where: targets(&wire.r#where)?,
        when: wire
            .when
            .iter()
            .map(|condition| Condition {
                key: condition.key.clone(),
                value: condition.value.clone(),
            })
            .collect(),
    })
}

fn target_of(wire: &proto::PolicyTarget) -> Result<Target, ServiceError> {
    use proto::policy_target::Target as Wire;
    let named = |entity: &proto::EntityRef| Named {
        r#type: entity.r#type.clone(),
        id: entity.id.clone(),
    };
    Ok(
        match wire
            .target
            .as_ref()
            .ok_or(ServiceError::Missing("target"))?
        {
            Wire::Entity(entity) => Target::One(named(entity)),
            Wire::Within(entity) => Target::Within(named(entity)),
            Wire::Kind(kind) => Target::Kind(kind.clone()),
            Wire::KindWithin(both) => Target::KindWithin(
                both.kind.clone(),
                named(
                    both.within
                        .as_ref()
                        .ok_or(ServiceError::Missing("within"))?,
                ),
            ),
        },
    )
}

fn response_of(report: Report) -> proto::CheckPolicyResponse {
    proto::CheckPolicyResponse {
        problems: report.problems.into_iter().map(problem_of).collect(),
        choices: report.choices.map(choices_to),
        text: report.text,
    }
}

/// A problem as the contract carries it.
pub(crate) fn problem_of(problem: Problem) -> proto::PolicyProblem {
    let number = |at: u32| i32::try_from(at).unwrap_or(0);
    let (line, column) = problem.at.unwrap_or_default();
    proto::PolicyProblem {
        message: problem.message,
        line: number(line),
        column: number(column),
    }
}

pub(crate) fn choices_to(choices: Choices) -> proto::PolicyChoices {
    proto::PolicyChoices {
        who: choices.who.into_iter().map(target_to).collect(),
        actions: choices.actions,
        r#where: choices.r#where.into_iter().map(target_to).collect(),
        when: choices
            .when
            .into_iter()
            .map(|condition| proto::PolicyCondition {
                key: condition.key,
                value: condition.value,
            })
            .collect(),
    }
}

fn target_to(target: Target) -> proto::PolicyTarget {
    use proto::policy_target::Target as Wire;
    let entity = |named: Named| proto::EntityRef {
        r#type: named.r#type,
        id: named.id,
    };
    proto::PolicyTarget {
        target: Some(match target {
            Target::One(named) => Wire::Entity(entity(named)),
            Target::Within(named) => Wire::Within(entity(named)),
            Target::Kind(kind) => Wire::Kind(kind),
            Target::KindWithin(kind, named) => Wire::KindWithin(proto::KindWithin {
                kind,
                within: Some(entity(named)),
            }),
        }),
    }
}
