#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{ACME, BOT, ENG, PEER, RIVAL, World, policy, worker_id, workers};

#[test]
fn a_bot_sends_inside_its_organization_through_its_worker_link() {
    let world = World::new();
    let policies = world.compose(&workers(), &[]);

    let decision = world.ask(&policies, BOT, "iam:message.send", PEER);
    assert_eq!(decision.outcome, Outcome::Allow);
    assert_eq!(decision.reasons, vec![Reason::Policy(worker_id(BOT))]);
}

#[test]
fn a_bot_sends_to_no_bot_of_another_organization() {
    let world = World::new();
    let policies = world.compose(&workers(), &[]);

    let decision = world.ask(&policies, BOT, "iam:message.send", RIVAL);
    assert_eq!(decision.outcome, Outcome::Deny);
    assert_eq!(
        decision.reasons,
        vec![Reason::Policy(PolicyId::new("tenant-isolation"))]
    );
}

#[test]
fn an_organization_narrows_sending_with_a_forbid() {
    let world = World::new();
    let guardrail = policy(
        "keep-bot-quiet",
        r#"forbid (
            principal == Iam::Bot::"grn:acme/iam/bot/bot",
            action == Iam::Action::"message.send",
            resource
        );"#,
    );
    let policies = world.compose(&workers(), &[guardrail]);

    let refused = world.ask(&policies, BOT, "iam:message.send", PEER);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(
        refused.reasons,
        vec![Reason::Policy(PolicyId::new("keep-bot-quiet"))]
    );

    let control = world.ask(&policies, PEER, "iam:message.send", BOT);
    assert_eq!(control.outcome, Outcome::Allow);
}

/// Mail to a bot that is not there yet is asked of the organization.
#[test]
fn a_bot_that_may_send_to_nobody_may_not_send_to_who_comes_next() {
    let world = World::new();
    let policies = world.compose(&workers(), &[]);
    let allowed = world.ask(&policies, BOT, "iam:message.send", ACME);
    assert_eq!(allowed.outcome, Outcome::Allow);
    assert_eq!(allowed.reasons, vec![Reason::Policy(worker_id(BOT))]);

    let quiet = policy(
        "quiet",
        r#"forbid (principal is Iam::Bot, action == Iam::Action::"message.send", resource);"#,
    );
    let policies = world.compose(&workers(), &[quiet]);
    let refused = world.ask(&policies, BOT, "iam:message.send", ACME);
    assert_eq!(refused.outcome, Outcome::Deny);
}

#[test]
fn a_bot_mails_a_team_of_its_organization_until_a_forbid_names_the_team() {
    let world = World::new();
    let allowed = world.ask(
        &world.compose(&workers(), &[]),
        BOT,
        "iam:message.send",
        ENG,
    );
    assert_eq!(allowed.outcome, Outcome::Allow);
    assert_eq!(allowed.reasons, vec![Reason::Policy(worker_id(BOT))]);

    let guardrail = policy(
        "leave-eng-alone",
        r#"forbid (
            principal is Iam::Bot,
            action == Iam::Action::"message.send",
            resource == Iam::Team::"grn:acme/iam/group/eng"
        );"#,
    );
    let policies = world.compose(&workers(), &[guardrail]);
    let refused = world.ask(&policies, BOT, "iam:message.send", ENG);
    assert_eq!(refused.outcome, Outcome::Deny);
    let control = world.ask(&policies, BOT, "iam:message.send", PEER);
    assert_eq!(control.outcome, Outcome::Allow);
}
