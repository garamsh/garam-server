#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{BOT, RIVAL, World, evaluation_in, policy};
use serde_json::json;

#[test]
fn a_bot_calls_a_tool_reaches_a_site_and_uses_a_secret_with_no_policy_written() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    for (action, context) in [
        ("iam:bot.tool-call", json!({"tool": "github"})),
        ("iam:bot.site-reach", json!({"site": "example.com"})),
        ("iam:bot.secret-use", json!({"secret": "deploy-key"})),
    ] {
        let decision = world.ask_in(&policies, BOT, action, BOT, context);
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
        assert_eq!(
            decision.reasons,
            vec![Reason::Policy(PolicyId::new("bot-pc-actions"))]
        );
    }
}

#[test]
fn an_organization_forbids_one_site_and_leaves_the_others() {
    let world = World::new();
    let guardrail = policy(
        "no-paste-sites",
        r#"forbid (
            principal is Iam::Bot,
            action == Iam::Action::"bot.site-reach",
            resource
        ) when { context.site == "paste.example" };"#,
    );
    let policies = world.compose(&[], &[guardrail]);

    let refused = world.ask_in(
        &policies,
        BOT,
        "iam:bot.site-reach",
        BOT,
        json!({"site": "paste.example"}),
    );
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(
        refused.reasons,
        vec![Reason::Policy(PolicyId::new("no-paste-sites"))]
    );

    let other = world.ask_in(
        &policies,
        BOT,
        "iam:bot.site-reach",
        BOT,
        json!({"site": "example.com"}),
    );
    assert_eq!(other.outcome, Outcome::Allow);
}

#[test]
fn tenant_isolation_denies_a_bot_every_action_on_a_bot_of_another_organization_though_the_permit_would_allow_it()
 {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let decision = world.ask_in(
        &policies,
        BOT,
        "iam:bot.tool-call",
        RIVAL,
        json!({"tool": "github"}),
    );
    assert_eq!(decision.outcome, Outcome::Deny);
    assert_eq!(
        decision.reasons,
        vec![Reason::Policy(PolicyId::new("tenant-isolation"))]
    );
}

#[test]
fn a_question_without_the_context_the_action_declares_is_refused() {
    let world = World::new();
    let refused = world
        .engine
        .request(&evaluation_in(BOT, "iam:bot.tool-call", BOT, json!({})));
    assert!(refused.is_err());
}
