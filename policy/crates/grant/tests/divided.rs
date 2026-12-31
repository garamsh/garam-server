//! ADR-0473 decision 18: a version stored before the actions were
//! divided answers each operation as it did, and in one stored since
//! the old name is a group of its parts.

#![cfg(test)]

mod fixture;

use std::str::FromStr;

use cedar_policy::{Effect, Policy, PolicyId};
use decision::{Decision, Evaluation, OrgGrn, OrgPolicies, Outcome, PolicySource};
use fixture::{ACME, ADMIN, ENG, MEMBER, Named, ORG, OWNER, World};
use grant::{Checked, compiled};
use serde_json::json;

/// An operation that now asks `part` on `resource`: what it asked
/// before, and whether it must name that itself.
struct Operation {
    part: &'static str,
    before: &'static str,
    resource: Named,
    named: bool,
}

const fn operation(part: &'static str, before: &'static str, resource: Named) -> Operation {
    Operation {
        part,
        before,
        resource,
        named: false,
    }
}

const fn beside(part: &'static str, before: &'static str, resource: Named) -> Operation {
    Operation {
        part,
        before,
        resource,
        named: true,
    }
}

const OPERATIONS: [Operation; 15] = [
    operation("org.edit", "org.update", ORG),
    operation("connection.manage", "org.update", ORG),
    operation("trust-policy.manage", "org.update", ORG),
    operation("plugin.manage", "org.update", ORG),
    operation("org.invitation-manage", "org.invite", ORG),
    operation("org.member-role", "org.invite", ORG),
    operation("org.member-suspend", "org.invite", ORG),
    operation("org.member-remove", "org.invite", ORG),
    operation("policy.link", "policy.attach", ORG),
    operation("group.grant", "policy.attach", ORG),
    operation("project.grant", "project.update", ORG),
    beside("group.grant", "group.create", ORG),
    beside("group.grant", "group.update", ENG),
    beside("project.grant", "project.create", ORG),
    beside("project.grant", "project.update", ORG),
];

/// Every shape a stored text compares the action in, for `old`.
fn shapes(old: &str) -> Vec<String> {
    let old = format!(r#"Iam::Action::"{old}""#);
    let read = r#"Iam::Action::"org.read""#;
    let at = format!(r#"resource in Iam::Org::"{ACME}""#);
    let mut texts = Vec::new();
    for effect in ["permit", "forbid"] {
        texts.push(format!("{effect} (principal, action == {old}, {at});"));
        texts.push(format!(
            "{effect} (principal, action in [{old}, {read}], {at});"
        ));
        texts.push(format!(
            "{effect} (principal, action in [{old}, {read}], {at}) when {{ [{old}].contains(action) }};"
        ));
        for condition in [
            format!("when {{ action == {old} }}"),
            format!("when {{ {old} == action }}"),
            format!("when {{ action != {old} }}"),
            format!("when {{ [{old}, {read}].contains(action) }}"),
            format!("when {{ !(action == {old}) }}"),
            format!("unless {{ action == {old} }}"),
        ] {
            texts.push(format!("{effect} (principal, action, {at}) {condition};"));
        }
    }
    texts
}

/// The world's role links with `policy` beside them.
struct With<'a> {
    world: &'a World,
    policy: Policy,
    earlier: bool,
}

impl PolicySource for With<'_> {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, decision::Cause> {
        let mut policies = self.world.active(org).await?;
        if org.as_str() == ACME {
            if self.earlier {
                policies.earlier.insert(self.policy.id().clone());
            }
            match self.policy.effect() {
                Effect::Permit => policies.permits.push(self.policy.clone()),
                Effect::Forbid => policies.guardrails.push(self.policy.clone()),
            }
        }
        Ok(policies)
    }
}

async fn ask<P: PolicySource>(
    world: &World,
    policies: &P,
    who: Named,
    action: &str,
    resource: Named,
    before: Option<&str>,
) -> Decision {
    let action = format!("iam:{action}");
    let mut gathered = world
        .engine
        .gather(
            world,
            &Evaluation {
                subject: decision::EntityRef {
                    entity_type: who.0,
                    id: who.1,
                },
                action: &action,
                resource: decision::EntityRef {
                    entity_type: resource.0,
                    id: resource.1,
                },
                context: json!({}),
            },
        )
        .await
        .unwrap();
    if let Some(before) = before {
        gathered = world
            .engine
            .asked_before(gathered, &action, &format!("iam:{before}"))
            .unwrap();
    }
    world.engine.judge(policies, &gathered).await.unwrap()
}

fn verbatim(source: &str) -> Policy {
    Policy::parse(Some(PolicyId::from_str("tried").unwrap()), source).unwrap()
}

#[tokio::test]
async fn a_version_stored_before_answers_each_operation_as_it_did() {
    let world = World::new();
    for operation in &OPERATIONS {
        for text in shapes(operation.before) {
            // The old action is asked of the text as it stands, which
            // is what the operation did when the version was stored.
            let then = With {
                world: &world,
                policy: verbatim(&text),
                earlier: false,
            };
            let now = With {
                world: &world,
                policy: verbatim(&text),
                earlier: true,
            };
            for who in [OWNER, ADMIN, MEMBER] {
                let resource = operation.resource;
                let was = ask(&world, &then, who, operation.before, resource, None).await;
                let named = operation.named.then_some(operation.before);
                let is = ask(&world, &now, who, operation.part, resource, named).await;
                assert_eq!(
                    is.outcome, was.outcome,
                    "{} of {who:?} under {text}",
                    operation.part
                );
            }
        }
    }
}

#[tokio::test]
async fn in_a_version_stored_since_an_old_name_holds_every_part() {
    let world = World::new();
    let org = OrgGrn::new(ACME);
    let right = world.owner_right().await;
    let grouped = OPERATIONS
        .iter()
        .filter(|operation| !operation.named && operation.before != "project.update");
    for operation in grouped {
        for text in shapes(operation.before) {
            let then = With {
                world: &world,
                policy: verbatim(&text),
                earlier: false,
            };
            // A set of actions of one namespace is refused where the
            // scope leaves the action open.
            if world.engine.validate(&[], &[verbatim(&text)]).is_err() {
                assert!(text.contains(".contains("), "{text}");
                continue;
            }
            let checked = match verbatim(&text).effect() {
                Effect::Forbid => Checked::Guardrail(&org),
                Effect::Permit => Checked::Permit(&right),
            };
            let now = With {
                world: &world,
                policy: compiled(&world.engine, checked, &text, "tried").unwrap(),
                earlier: false,
            };
            for who in [OWNER, ADMIN, MEMBER] {
                let resource = operation.resource;
                let was = ask(&world, &then, who, operation.before, resource, None).await;
                let is = ask(&world, &now, who, operation.part, resource, None).await;
                assert_eq!(
                    is.outcome, was.outcome,
                    "{} of {who:?} under {text}",
                    operation.part
                );
            }
        }
    }
}

/// Both kinds in one decision: a `forbid` of either denies, and a
/// `permit` of either allows.
#[tokio::test]
async fn one_decision_takes_both_kinds() {
    let world = World::new();
    let scoped = |effect: &str, action: &str| {
        verbatim(&format!(
            r#"{effect} (principal, action == Iam::Action::"{action}", resource in Iam::Org::"{ACME}");"#
        ))
    };
    let permitted = With {
        world: &world,
        policy: scoped("permit", "org.update"),
        earlier: true,
    };
    let is = ask(&world, &permitted, MEMBER, "org.edit", ORG, None).await;
    assert_eq!(is.outcome, Outcome::Allow);
    // A part's `forbid` stored since wins over a role held before.
    let forbidden = With {
        world: &world,
        policy: scoped("forbid", "org.edit"),
        earlier: false,
    };
    let is = ask(&world, &forbidden, ADMIN, "org.edit", ORG, None).await;
    assert_eq!(is.outcome, Outcome::Deny);
    let is = ask(&world, &forbidden, ADMIN, "connection.manage", ORG, None).await;
    assert_eq!(is.outcome, Outcome::Allow);
}

#[tokio::test]
async fn only_a_write_beside_a_grant_may_be_named() {
    let world = World::new();
    let gathered = world
        .engine
        .gather(
            &world,
            &Evaluation {
                subject: decision::EntityRef {
                    entity_type: MEMBER.0,
                    id: MEMBER.1,
                },
                action: "iam:org.edit",
                resource: decision::EntityRef {
                    entity_type: ORG.0,
                    id: ORG.1,
                },
                context: json!({}),
            },
        )
        .await
        .unwrap();
    let named = world
        .engine
        .asked_before(gathered, "iam:org.edit", "iam:org.read");
    assert!(named.is_err(), "{named:?}");
}

/// The longest comparison a write admits, naming a divided action, is
/// taken and read on a stack of the size a request runs on.
#[test]
fn the_longest_text_naming_a_divided_action_is_taken() {
    let read = std::thread::Builder::new()
        .stack_size(1024 * 1024)
        .spawn(|| {
            let engine = decision::Engine::load().unwrap();
            let terms = vec!["1"; 1900].join("+");
            let text = format!(
                r#"forbid (principal, action == Iam::Action::"org.update", resource) when {{ {terms} == 1 }};"#
            );
            let org = OrgGrn::new(ACME);
            compiled(&engine, Checked::Guardrail(&org), &text, "tried").map(|_| ())
        })
        .unwrap()
        .join()
        .unwrap();
    assert!(read.is_ok(), "{read:?}");
}
