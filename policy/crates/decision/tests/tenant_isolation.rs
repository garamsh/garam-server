#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason, Role, RoleScope};
use fixture::{
    ACME, BOT, ENG, GLOBEX, KIM, LEE, MIA, Named, OUTSIDER, RIVAL, STRANGER, WEB, World, link,
    policy,
};
use serde_json::json;

const EVERYTHING: &str = "permit (principal, action, resource);";

fn decided_by_isolation() -> Vec<Reason> {
    vec![Reason::Policy(PolicyId::new("tenant-isolation"))]
}

#[test]
fn a_role_linked_across_organizations_is_refused() {
    let world = World::new();
    let outsider = link(Role::Owner, RoleScope::Organization, LEE, GLOBEX);
    let insider = link(Role::Owner, RoleScope::Organization, MIA, GLOBEX);
    let policies = world.compose(&[outsider, insider], &[]);

    let refused = world.ask(&policies, LEE, "iam:bot.read", RIVAL);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, decided_by_isolation());

    let control = world.ask(&policies, MIA, "iam:bot.read", RIVAL);
    assert_eq!(control.outcome, Outcome::Allow);
}

#[test]
fn a_user_only_in_a_team_is_refused_though_the_team_holds_the_role() {
    let world = World::new();
    let held_by_team = link(Role::Member, RoleScope::Organization, ENG, ACME);
    let policies = world.compose(&[held_by_team], &[]);

    let refused = world.ask(&policies, OUTSIDER, "iam:bot.read", BOT);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, decided_by_isolation());

    let control = world.ask(&policies, KIM, "iam:bot.read", BOT);
    assert_eq!(control.outcome, Outcome::Allow);
}

#[test]
fn a_user_only_in_a_team_is_refused_though_a_role_names_it() {
    let world = World::new();
    let direct = link(Role::Member, RoleScope::Organization, OUTSIDER, ACME);
    let member = link(Role::Member, RoleScope::Organization, LEE, ACME);
    let policies = world.compose(&[direct, member], &[]);

    let refused = world.ask(&policies, OUTSIDER, "iam:bot.read", BOT);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, decided_by_isolation());

    let control = world.ask(&policies, LEE, "iam:bot.read", BOT);
    assert_eq!(control.outcome, Outcome::Allow);
}

#[test]
fn a_user_only_in_a_project_is_refused_though_the_project_holds_the_role() {
    let world = World::new();
    let held_by_project = link(Role::Member, RoleScope::TeamOrProject, WEB, WEB);
    let policies = world.compose(&[held_by_project], &[]);

    let refused = world.ask(&policies, STRANGER, "iam:project.read", WEB);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, decided_by_isolation());

    let control = world.ask(&policies, KIM, "iam:project.read", WEB);
    assert_eq!(control.outcome, Outcome::Allow);
}

#[test]
fn a_user_in_two_organizations_is_admitted_to_each_it_holds_a_grant_in() {
    let world = World::new();
    let in_acme = link(Role::Member, RoleScope::Organization, KIM, ACME);
    let in_globex = link(Role::Member, RoleScope::Organization, KIM, GLOBEX);

    let one = world.compose(std::slice::from_ref(&in_acme), &[]);
    assert_eq!(
        world.ask(&one, KIM, "iam:bot.read", BOT).outcome,
        Outcome::Allow
    );
    let ungranted = world.ask(&one, KIM, "iam:bot.read", RIVAL);
    assert_eq!(ungranted.outcome, Outcome::Deny);
    assert_eq!(ungranted.reasons, Vec::new());

    let both = world.compose(&[in_acme, in_globex], &[]);
    assert_eq!(
        world.ask(&both, KIM, "iam:bot.read", BOT).outcome,
        Outcome::Allow
    );
    assert_eq!(
        world.ask(&both, KIM, "iam:bot.read", RIVAL).outcome,
        Outcome::Allow
    );
}

#[test]
fn no_policy_overrides_isolation_on_any_action_an_organization_answers() {
    let world = World::new();
    let policies = world.compose(&[], &[policy("everything", EVERYTHING)]);
    let mut decided = 0;

    let actions = world
        .engine
        .manifests()
        .services()
        .iter()
        .flat_map(|service| &service.actions)
        .filter(|action| action.applies_to.is_some());
    for action in actions {
        let name = action.name.as_str();
        let ask = |org: Named| {
            // One a person is asked only as the owner a bot acts for is
            // asked so.
            let request = [json!({"acted": true}), json!({})]
                .into_iter()
                .find_map(|context| {
                    let question = fixture::evaluation_in(LEE, name, org, context);
                    world.engine.request(&question).ok()
                })?;
            Some(world.engine.decide(&request, &policies, &world.entities))
        };
        let (Some(foreign), Some(own)) = (ask(GLOBEX), ask(ACME)) else {
            continue;
        };
        decided += 1;
        assert_eq!(foreign.outcome, Outcome::Deny, "{name} crossed");
        assert_eq!(foreign.reasons, decided_by_isolation(), "{name}");
        assert_eq!(own.outcome, Outcome::Allow, "{name} control");
    }

    assert!(decided > 50, "only {decided} actions were decided");
}
