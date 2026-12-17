#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{ACME, BOT, GLOBEX, World, policy};
use serde_json::json;

#[test]
fn a_bot_reads_and_works_its_organizations_products_with_no_policy_written() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    for action in ["iam:product.read", "iam:product.work"] {
        let decision = world.ask_in(&policies, BOT, action, ACME, json!({}));
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
        assert_eq!(
            decision.reasons,
            vec![Reason::Policy(PolicyId::new("bot-product-work"))]
        );
    }
}

#[test]
fn a_bot_is_not_permitted_to_manage_a_product() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let decision = world.ask_in(&policies, BOT, "iam:product.manage", ACME, json!({}));
    assert_eq!(decision.outcome, Outcome::Deny);
}

#[test]
fn an_organization_forbids_a_bot_the_board_with_one_policy() {
    let world = World::new();
    let guardrail = policy(
        "no-bot-board",
        r#"forbid (
            principal is Iam::Bot,
            action == Iam::Action::"product.work",
            resource
        );"#,
    );
    let policies = world.compose(&[], &[guardrail]);

    let refused = world.ask_in(&policies, BOT, "iam:product.work", ACME, json!({}));
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(
        refused.reasons,
        vec![Reason::Policy(PolicyId::new("no-bot-board"))]
    );

    let read = world.ask_in(&policies, BOT, "iam:product.read", ACME, json!({}));
    assert_eq!(read.outcome, Outcome::Allow);
}

#[test]
fn tenant_isolation_denies_a_bot_the_products_of_another_organization() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let decision = world.ask_in(&policies, BOT, "iam:product.read", GLOBEX, json!({}));
    assert_eq!(decision.outcome, Outcome::Deny);
    assert_eq!(
        decision.reasons,
        vec![Reason::Policy(PolicyId::new("tenant-isolation"))]
    );
}
