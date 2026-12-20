#![cfg(test)]

mod fixture;

use decision::{Outcome, Reason, Role, RoleLink, RoleScope};
use fixture::{ACME, BOT, KIM, LEE, PEER, World, link};

/// The link the platform writes for the member who registered `BOT`
/// (ADR-0351).
fn lee_owns_bot() -> RoleLink {
    link(Role::Owner, RoleScope::Bot, LEE, BOT)
}

/// What only a bot's owner holds on it: watching it, which its memory
/// is read by, running it on a PC, and reading and ending its
/// registration.
const OWNED: [&str; 3] = ["iam:bot.watch", "iam:bot.pc-host", "iam:bot.register"];

#[test]
fn a_bots_owner_holds_what_an_owner_does_on_that_bot() {
    let world = World::new();
    let link = lee_owns_bot();
    let policies = world.compose(std::slice::from_ref(&link), &[]);

    for action in OWNED {
        let decision = world.ask(&policies, LEE, action, BOT);
        assert_eq!(decision.outcome, Outcome::Allow, "{action}");
        assert_eq!(decision.reasons, vec![Reason::Policy(link.id.clone())]);
    }
}

#[test]
fn a_bots_owner_holds_nothing_on_another_bot_or_on_the_organization() {
    let world = World::new();
    let policies = world.compose(&[lee_owns_bot()], &[]);

    for action in OWNED {
        let other = world.ask(&policies, LEE, action, PEER);
        assert_eq!(other.outcome, Outcome::Deny, "{action} on another bot");
    }
    let accept = world.ask(&policies, LEE, "iam:bot.register", ACME);
    assert_eq!(
        accept.outcome,
        Outcome::Deny,
        "accepting is asked of the organization, which the link does not reach"
    );
}

/// An organization's administrator and owner reach every bot of it, and
/// still neither watch a member's bot nor run it: those are its owner's
/// alone. Ending a registration stays theirs too (ADR-0251).
#[test]
fn an_organizations_roles_do_not_reach_what_a_bots_owner_holds() {
    let world = World::new();
    for role in [Role::Owner, Role::Admin, Role::Member] {
        let policies = world.compose(&[link(role, RoleScope::Organization, KIM, ACME)], &[]);
        for action in ["iam:bot.watch", "iam:bot.pc-host"] {
            let decision = world.ask(&policies, KIM, action, BOT);
            assert_eq!(decision.outcome, Outcome::Deny, "{role:?} {action}");
        }
        let end = world.ask(&policies, KIM, "iam:bot.register", BOT);
        let registrar = role != Role::Member;
        assert_eq!(
            end.outcome == Outcome::Allow,
            registrar,
            "{role:?} bot.register"
        );
    }
}

/// A bot's scope holds the owner role alone, and only on a bot.
#[test]
fn a_bot_scope_link_of_another_role_or_on_another_resource_is_refused() {
    let world = World::new();
    for role in [Role::Admin, Role::Member, Role::Worker] {
        let refused = world
            .engine
            .compose(&[link(role, RoleScope::Bot, LEE, BOT)], &[]);
        assert!(
            matches!(refused, Err(decision::Error::RoleLinkRole { .. })),
            "{role:?}"
        );
    }
    let refused = world
        .engine
        .compose(&[link(Role::Owner, RoleScope::Bot, LEE, ACME)], &[]);
    assert!(matches!(
        refused,
        Err(decision::Error::RoleLinkScope { .. })
    ));
}
