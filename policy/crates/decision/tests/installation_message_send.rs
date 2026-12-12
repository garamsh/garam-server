//! An installation's `message.send`, a fixed policy of its app: agents
//! of its own organization alone (ADR-0192 decision 7).

#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{BARE_APP, BOT, CODEHUB, KIM, RIVAL, World, policy};

fn reason(id: &str) -> Reason {
    Reason::Policy(PolicyId::new(id))
}

#[test]
fn an_installation_holding_it_sends_to_an_agent_of_its_organization() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let sent = world.ask(&policies, CODEHUB, "iam:message.send", BOT);
    assert_eq!(sent.outcome, Outcome::Allow, "{sent:?}");
    assert_eq!(sent.reasons, vec![reason("installation-message-send")]);

    let bare = world.ask(&policies, BARE_APP, "iam:message.send", BOT);
    assert_eq!(bare.outcome, Outcome::Deny);
    assert_eq!(bare.reasons, Vec::new());
}

#[test]
fn an_installation_sends_to_no_agent_of_another_organization() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let foreign = world.ask(&policies, CODEHUB, "iam:message.send", RIVAL);
    assert_eq!(foreign.outcome, Outcome::Deny);
    assert_eq!(foreign.reasons, vec![reason("tenant-isolation")]);
}

#[test]
fn an_installation_sends_to_nothing_but_an_agent() {
    let world = World::new();

    let request = world
        .engine
        .request(&fixture::evaluation(CODEHUB, "iam:message.send", KIM));
    assert!(request.is_err(), "the schema admits no user recipient");
}

#[test]
fn an_organization_narrows_an_installation_with_a_forbid() {
    let world = World::new();
    let guardrail = policy(
        "keep-codehub-quiet",
        r#"forbid (
            principal == Iam::Installation::"grn:acme/iam/installation/codehub",
            action == Iam::Action::"message.send",
            resource
        );"#,
    );
    let policies = world.compose(&[], &[guardrail]);

    let refused = world.ask(&policies, CODEHUB, "iam:message.send", BOT);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, vec![reason("keep-codehub-quiet")]);
}
