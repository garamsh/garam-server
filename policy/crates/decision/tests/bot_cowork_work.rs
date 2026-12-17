#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{ACME, BOT, GLOBEX, World, policy};
use serde_json::json;

#[test]
fn a_bot_reads_and_writes_its_organizations_cowork_with_no_policy_written() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    for action in ["iam:document.read", "iam:document.write"] {
        let decision = world.ask_in(&policies, BOT, action, ACME, json!({}));
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
        assert_eq!(
            decision.reasons,
            vec![Reason::Policy(PolicyId::new("bot-cowork-work"))]
        );
    }
}

#[test]
fn an_organization_forbids_a_bot_writing_its_cowork_with_one_policy() {
    let world = World::new();
    let guardrail = policy(
        "no-bot-cowork-write",
        r#"forbid (
            principal is Iam::Bot,
            action == Iam::Action::"document.write",
            resource
        );"#,
    );
    let policies = world.compose(&[], &[guardrail]);

    let refused = world.ask_in(&policies, BOT, "iam:document.write", ACME, json!({}));
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(
        refused.reasons,
        vec![Reason::Policy(PolicyId::new("no-bot-cowork-write"))]
    );

    let read = world.ask_in(&policies, BOT, "iam:document.read", ACME, json!({}));
    assert_eq!(read.outcome, Outcome::Allow);
}

#[test]
fn tenant_isolation_denies_a_bot_the_cowork_of_another_organization() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let decision = world.ask_in(&policies, BOT, "iam:document.read", GLOBEX, json!({}));
    assert_eq!(decision.outcome, Outcome::Deny);
    assert_eq!(
        decision.reasons,
        vec![Reason::Policy(PolicyId::new("tenant-isolation"))]
    );
}
