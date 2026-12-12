//! An installation's `bot.host`, a fixed policy of its app: it hosts
//! bots on itself alone (ADR-0246 decision 1).

#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Reason};
use fixture::{BARE_APP, CODEHUB, DEFAULT_CLUSTER, GLOBEX_DEFAULT_CLUSTER, World, policy};

fn reason(id: &str) -> Reason {
    Reason::Policy(PolicyId::new(id))
}

#[test]
fn an_installation_holding_it_hosts_bots_on_itself() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let hosted = world.ask(&policies, DEFAULT_CLUSTER, "iam:bot.host", DEFAULT_CLUSTER);
    assert_eq!(hosted.outcome, Outcome::Allow, "{hosted:?}");
    assert_eq!(hosted.reasons, vec![reason("installation-bot-host")]);
}

#[test]
fn an_installation_without_it_hosts_nothing() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let bare = world.ask(&policies, BARE_APP, "iam:bot.host", BARE_APP);
    assert_eq!(bare.outcome, Outcome::Deny);
    assert_eq!(bare.reasons, Vec::new());
}

#[test]
fn an_installation_holding_it_hosts_for_no_other_installation() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let other = world.ask(&policies, DEFAULT_CLUSTER, "iam:bot.host", CODEHUB);
    assert_eq!(other.outcome, Outcome::Deny);
}

#[test]
fn another_organizations_installation_hosts_nothing_for_this_one() {
    let world = World::new();
    let policies = world.compose(&[], &[]);

    let control = world.ask(
        &policies,
        GLOBEX_DEFAULT_CLUSTER,
        "iam:bot.host",
        GLOBEX_DEFAULT_CLUSTER,
    );
    assert_eq!(control.outcome, Outcome::Allow, "{control:?}");
    let across = world.ask(
        &policies,
        DEFAULT_CLUSTER,
        "iam:bot.host",
        GLOBEX_DEFAULT_CLUSTER,
    );
    assert_eq!(across.outcome, Outcome::Deny);
    let reverse = world.ask(
        &policies,
        GLOBEX_DEFAULT_CLUSTER,
        "iam:bot.host",
        DEFAULT_CLUSTER,
    );
    assert_eq!(reverse.outcome, Outcome::Deny);
}

#[test]
fn an_organization_narrows_it_with_a_forbid() {
    let world = World::new();
    let guardrail = policy(
        "stop-default-cluster",
        r#"forbid (
            principal == Iam::Installation::"grn:acme/iam/installation/garam-default-cluster",
            action == Iam::Action::"bot.host",
            resource
        );"#,
    );
    let policies = world.compose(&[], &[guardrail]);

    let refused = world.ask(&policies, DEFAULT_CLUSTER, "iam:bot.host", DEFAULT_CLUSTER);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(refused.reasons, vec![reason("stop-default-cluster")]);
}
