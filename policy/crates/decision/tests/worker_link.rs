#![cfg(test)]

mod fixture;

use decision::{Outcome, Reason, Role, RoleScope};
use fixture::{ACME, BOT, ENG, GLOBEX, KIM, LEE, PEER, World, link, policy, worker};
use serde_json::json;

/// What a live bot does in its organization, each with the context its
/// action declares: the work `role-worker` holds (ADR-0351) and the
/// reads of whom a bot can write to (ADR-0394).
fn work() -> Vec<(&'static str, fixture::Named, serde_json::Value)> {
    vec![
        ("iam:org.member-list", ACME, json!({})),
        ("iam:group.read", ENG, json!({})),
        ("iam:group.member-list", ENG, json!({})),
        ("iam:bot.read", PEER, json!({})),
        ("iam:presence.read", ACME, json!({})),
        ("iam:document.read", ACME, json!({})),
        ("iam:document.write", ACME, json!({})),
        ("iam:product.read", ACME, json!({})),
        ("iam:product.work", ACME, json!({})),
        ("iam:message.send", PEER, json!({})),
        ("iam:bot.tool-call", BOT, json!({"tool": "github"})),
        ("iam:bot.site-reach", BOT, json!({"site": "example.com"})),
        ("iam:bot.secret-use", BOT, json!({"secret": "deploy-key"})),
    ]
}

/// How many of [`work`] a person is asked by themself too: all but what
/// only a bot, or the owner it acts for, does.
const ASKED_OF_A_MEMBER_TOO: usize = 9;

/// No system policy grants a bot anything: a bot without its worker
/// link does none of its work, as a person without a role does none of
/// a member's (ADR-0351).
#[test]
fn a_bot_without_a_worker_link_does_none_of_its_work() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    for (action, resource, context) in work() {
        let decision = world.ask_in(&policies, BOT, action, resource, context);
        assert_eq!(decision.outcome, Outcome::Deny, "{action}");
        assert!(
            decision.reasons.is_empty(),
            "{action}: {:?}",
            decision.reasons
        );
    }
}

/// The control: the same questions with the link written.
#[test]
fn a_bot_with_its_worker_link_does_all_of_its_work() {
    let world = World::new();
    let link = worker(BOT);
    let policies = world.compose(std::slice::from_ref(&link), &[]);

    for (action, resource, context) in work() {
        let decision = world.ask_in(&policies, BOT, action, resource, context);
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
        assert_eq!(decision.reasons, vec![Reason::Policy(link.id.clone())]);
    }
}

/// The worker role holds no more than those: none of the
/// rest of a member's, so a bot makes and renames no bot through it.
#[test]
fn the_worker_role_holds_nothing_else_of_a_members() {
    let world = World::new();
    let policies = world.compose(&[worker(BOT)], &[]);

    for action in [
        "iam:bot.create",
        "iam:bot.rename",
        "iam:org.read",
        "iam:project.read",
        "iam:group.member-add",
    ] {
        let decision = world.ask(&policies, BOT, action, ACME);
        assert_eq!(decision.outcome, Outcome::Deny, "{action}");
    }
}

/// It is a role as any other: a person linked to it reads and writes
/// the organization's Cowork, and is asked the actions a bot does as
/// well, as the owner a bot acts for (ADR-0374 decision 4), which the
/// question says by `acted`.
#[test]
fn a_person_linked_to_the_worker_role_holds_its_work() {
    let world = World::new();
    let policies = world.compose(
        &[link(Role::Worker, RoleScope::Organization, KIM, ACME)],
        &[],
    );

    let read = world.ask(&policies, KIM, "iam:document.write", ACME);
    assert_eq!(read.outcome, Outcome::Allow);

    for (action, resource, context) in work().into_iter().skip(ASKED_OF_A_MEMBER_TOO) {
        let mut context = context;
        context["acted"] = json!(true);
        let decision = world.ask_in(&policies, KIM, action, resource, context);
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
    }
}

/// A person who names no actor is no owner of a bot: the four actions a
/// bot does are denied them whatever role they hold, with the context
/// saying so or saying nothing (ADR-0374 decision 4).
#[test]
fn a_person_with_the_worker_role_and_no_actor_is_denied_what_a_bot_does() {
    let world = World::new();
    let policies = world.compose(
        &[link(Role::Worker, RoleScope::Organization, KIM, ACME)],
        &[],
    );

    for (action, resource, context) in work().into_iter().skip(ASKED_OF_A_MEMBER_TOO) {
        let silent = world.ask_in(&policies, KIM, action, resource, context.clone());
        assert_eq!(silent.outcome, Outcome::Deny, "{action} with no acted");
        let mut context = context;
        context["acted"] = json!(false);
        let alone = world.ask_in(&policies, KIM, action, resource, context);
        assert_eq!(alone.outcome, Outcome::Deny, "{action} with acted false");
    }
}

/// A person no role links is not the owner of anything: the owner side
/// of a delegated bot's tool call is denied, so the bot's own allowance
/// alone does not open it.
#[test]
fn a_person_with_no_role_is_denied_a_tool_call() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let tool = world.ask_in(
        &policies,
        KIM,
        "iam:bot.tool-call",
        BOT,
        json!({"tool": "github", "acted": true}),
    );
    assert_eq!(tool.outcome, Outcome::Deny);
}

/// The worker role is an organization's: a team's or a project's scope
/// has no template of it, and the link is refused rather than read.
#[test]
fn a_worker_link_on_a_team_is_refused() {
    let world = World::new();
    let refused = world.engine.compose(
        &[link(
            Role::Worker,
            RoleScope::TeamOrProject,
            BOT,
            fixture::ENG,
        )],
        &[],
    );
    assert!(matches!(refused, Err(decision::Error::RoleLinkRole { .. })));
}

/// A person writes to another person of the organization by themself
/// (garam ADR-0498 decision 4): `message.send` on the organization, which
/// a member's role holds and an organization can forbid. It opens no bot,
/// no team and no other organization to a person with no actor.
#[test]
fn a_member_writes_to_a_person_by_themself_and_to_no_bot_or_team() {
    let world = World::new();
    let member = link(Role::Member, RoleScope::Organization, LEE, ACME);
    let policies = world.compose(std::slice::from_ref(&member), &[]);

    let sent = world.ask(&policies, LEE, "iam:message.send", ACME);
    assert_eq!(sent.outcome, Outcome::Allow);
    assert_eq!(sent.reasons, vec![Reason::Policy(member.id.clone())]);
    for what in [PEER, ENG, GLOBEX] {
        let decision = world.ask(&policies, LEE, "iam:message.send", what);
        assert_eq!(decision.outcome, Outcome::Deny, "{what:?}");
    }

    let no_role = world.ask(&world.compose(&[], &[]), LEE, "iam:message.send", ACME);
    assert_eq!(no_role.outcome, Outcome::Deny, "with no role");

    let forbid = policy(
        "no-writing",
        r#"forbid (principal, action == Iam::Action::"message.send", resource);"#,
    );
    let narrowed = world.compose(&[member], &[forbid]);
    let decision = world.ask(&narrowed, LEE, "iam:message.send", ACME);
    assert_eq!(decision.outcome, Outcome::Deny, "under a forbid");
}
