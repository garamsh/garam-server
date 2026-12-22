//! What the policies the platform writes for a Cowork page do in a
//! decision (garam-server ADR-0356 decision 9, ADR-0373): a share is a
//! permit on the page, "only those listed" and a bot's home are forbids
//! on it and what is under it, and an organization's default role is a
//! permit for its members.

#![cfg(test)]

mod fixture;

use cedar_policy::PolicyId;
use decision::{Outcome, Policies, Reason, Role, RoleLink, RoleScope};
use fixture::*;
use serde_json::{Value, json};

const READ: &str = "iam:document.read";
const COMMENT: &str = "iam:document.comment";
const WRITE: &str = "iam:document.write";
const MANAGE: &str = "iam:document.manage";

/// A page at the top of acme, a page under it, a page at the top that
/// is listed only, and a bot's home with its memory page.
const PLAN: Named = ("Iam::Document", "grn:acme/iam/document/plan");
const SUB: Named = ("Iam::Document", "grn:acme/iam/document/sub");
const SECRET: Named = ("Iam::Document", "grn:acme/iam/document/secret");
const SECRET_LISTING: Named = ("Iam::Listing", "grn:acme/iam/listing/secret");
const HOME: Named = ("Iam::Document", "grn:acme/iam/document/home");
const MEMORY: Named = ("Iam::Document", "grn:acme/iam/document/memory");

fn reference(named: Named) -> Value {
    json!({"type": named.0, "id": named.1})
}

fn page(named: Named, parent: Named) -> Value {
    json!({
        "uid": reference(named),
        "attrs": {"org": {"__entity": reference(ACME)}},
        "parents": [reference(parent)],
    })
}

/// The fixture's directory with the pages above and with lee and kim
/// in the listing of the secret page; `under_plan` says where `sub` is.
fn world_with(sub_under: Named) -> World {
    let mut directory = directory();
    let entities = directory.as_array_mut().expect("a list of entities");
    for entry in entities.iter_mut() {
        let id = entry["uid"]["id"].as_str().unwrap_or_default().to_owned();
        if id == LEE.1 || id == KIM.1 {
            entry["parents"]
                .as_array_mut()
                .expect("parents")
                .push(reference(SECRET_LISTING));
        }
    }
    entities.extend([
        page(PLAN, ACME),
        page(SUB, sub_under),
        json!({
            "uid": reference(SECRET),
            "attrs": {"org": {"__entity": reference(ACME)}},
            "parents": [reference(ACME), reference(ACME_MEMBERS)],
        }),
        page(HOME, ACME),
        page(MEMORY, HOME),
        json!({
            "uid": reference(SECRET_LISTING),
            "attrs": {"org": {"__entity": reference(ACME)}},
            "parents": [reference(ACME)],
        }),
    ]);
    let engine = decision::Engine::load().expect("the system tier loads");
    let entities = engine.entities(directory).expect("the directory conforms");
    World { engine, entities }
}

fn world() -> World {
    world_with(PLAN)
}

fn members(who: &[Named]) -> Vec<RoleLink> {
    who.iter()
        .map(|principal| link(Role::Member, RoleScope::Organization, *principal, ACME))
        .collect()
}

fn allowed(world: &World, policies: &Policies, who: Named, action: &str, what: Named) -> bool {
    world.ask(policies, who, action, what).outcome == Outcome::Allow
}

#[test]
fn a_member_holds_read_alone_so_a_page_comes_from_a_share_or_the_default_role() {
    let world = world();
    let policies = world.compose(&members(&[LEE]), &[]);

    assert!(allowed(&world, &policies, LEE, READ, PLAN));
    for action in [COMMENT, WRITE, MANAGE] {
        assert!(!allowed(&world, &policies, LEE, action, PLAN), "{action}");
    }
}

#[test]
fn a_share_is_one_permit_that_reaches_the_page_and_what_is_under_it() {
    let world = world();
    let share = policy(
        "doc-share-comment-1",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action in [Iam::Action::"document.read", Iam::Action::"document.comment"],
            resource in Iam::Document::"grn:acme/iam/document/plan"
        );"#,
    );
    let policies = world.compose(&members(&[LEE]), &[share]);

    let comment = world.ask(&policies, LEE, COMMENT, PLAN);
    assert_eq!(comment.outcome, Outcome::Allow);
    assert_eq!(
        comment.reasons,
        vec![Reason::Policy(PolicyId::new("doc-share-comment-1"))]
    );
    assert!(allowed(&world, &policies, LEE, COMMENT, SUB), "under it");
    assert!(!allowed(&world, &policies, LEE, WRITE, PLAN), "not edit");
    assert!(
        !allowed(&world, &policies, LEE, COMMENT, SECRET),
        "another page"
    );
    assert!(
        !allowed(&world, &policies, LEE, COMMENT, ACME),
        "not the organization"
    );
}

#[test]
fn a_share_with_a_team_reaches_whoever_is_in_it() {
    let world = world();
    let share = policy(
        "doc-share-edit-1",
        r#"permit (
            principal in Iam::Team::"grn:acme/iam/group/eng",
            action in [Iam::Action::"document.read", Iam::Action::"document.comment",
                       Iam::Action::"document.write"],
            resource in Iam::Document::"grn:acme/iam/document/plan"
        );"#,
    );
    let policies = world.compose(&members(&[LEE, KIM]), &[share]);

    assert!(
        allowed(&world, &policies, KIM, WRITE, PLAN),
        "kim is in eng"
    );
    assert!(
        allowed(&world, &policies, BOT, WRITE, SUB),
        "so is the bot of eng"
    );
    assert!(!allowed(&world, &policies, LEE, WRITE, PLAN), "lee is not");
    assert!(!allowed(&world, &policies, KIM, MANAGE, PLAN), "no manage");
}

#[test]
fn a_bot_is_shared_a_page_as_a_person_is() {
    let world = world();
    let share = policy(
        "doc-share-edit-2",
        r#"permit (
            principal == Iam::Bot::"grn:acme/iam/bot/bot",
            action in [Iam::Action::"document.read", Iam::Action::"document.write"],
            resource in Iam::Document::"grn:acme/iam/document/plan"
        );"#,
    );
    let policies = world.compose(&[], &[share]);

    assert!(allowed(&world, &policies, BOT, WRITE, SUB));
    assert!(!allowed(&world, &policies, PEER, READ, PLAN));
}

#[test]
fn only_those_listed_forbids_everyone_not_in_the_listing_even_an_owner() {
    let world = world();
    let listed = policy(
        "doc-listed-1",
        r#"forbid (
            principal,
            action,
            resource in Iam::Document::"grn:acme/iam/document/secret"
        ) unless { principal in Iam::Listing::"grn:acme/iam/listing/secret" };"#,
    );
    let share = |id: &str, who: Named| {
        policy(
            id,
            &format!(
                r#"permit (
                    principal == Iam::User::"{}",
                    action in [Iam::Action::"document.read"],
                    resource in Iam::Document::"grn:acme/iam/document/secret"
                );"#,
                who.1
            ),
        )
    };
    let shares = [
        listed,
        share("doc-share-view-1", LEE),
        share("doc-share-view-2", KIM),
    ];
    let links = [
        link(Role::Owner, RoleScope::Organization, PEER, ACME),
        link(Role::Member, RoleScope::Organization, LEE, ACME),
        link(Role::Member, RoleScope::Organization, KIM, ACME),
    ];
    let policies = world.compose(&links, &shares);

    assert!(
        allowed(&world, &policies, LEE, READ, SECRET),
        "lee is listed"
    );
    assert!(
        allowed(&world, &policies, KIM, READ, SECRET),
        "kim is listed"
    );
    let refused = world.ask(&policies, PEER, READ, SECRET);
    assert_eq!(refused.outcome, Outcome::Deny);
    assert_eq!(
        refused.reasons,
        vec![Reason::Policy(PolicyId::new("doc-listed-1"))]
    );
    assert!(allowed(&world, &policies, PEER, READ, PLAN), "beside it");
}

#[test]
fn a_bots_home_is_the_bots_and_its_owners_alone() {
    let world = world();
    let home = policy(
        "doc-home-1",
        r#"forbid (
            principal,
            action,
            resource in Iam::Document::"grn:acme/iam/document/home"
        ) unless {
            principal == Iam::Bot::"grn:acme/iam/bot/bot"
            || principal == Iam::User::"grn:acme/iam/user/lee"
        };"#,
    );
    let links = [
        link(Role::Owner, RoleScope::Organization, KIM, ACME),
        link(Role::Member, RoleScope::Organization, LEE, ACME),
        worker(BOT),
        worker(PEER),
    ];
    let policies = world.compose(&links, &[home]);

    assert!(allowed(&world, &policies, BOT, WRITE, MEMORY), "the bot");
    assert!(allowed(&world, &policies, LEE, READ, MEMORY), "its owner");
    for action in [READ, MANAGE] {
        assert!(!allowed(&world, &policies, KIM, action, HOME), "{action}");
    }
    assert!(
        !allowed(&world, &policies, PEER, READ, MEMORY),
        "another bot"
    );
}

#[test]
fn the_default_role_is_one_permit_for_the_members_of_the_organization() {
    let world = world();
    let default = policy(
        "doc-default-comment-1",
        r#"permit (
            principal is Iam::User in Iam::OrgMembers::"grn:root/iam/org/acme",
            action in [Iam::Action::"document.read", Iam::Action::"document.comment"],
            resource in Iam::Org::"grn:root/iam/org/acme"
        )
        unless { resource in Iam::OrgMembers::"grn:root/iam/org/acme" };"#,
    );
    let policies = world.compose(&members(&[LEE]), &[default]);

    assert!(allowed(&world, &policies, LEE, COMMENT, PLAN));
    assert!(allowed(&world, &policies, LEE, COMMENT, ACME));
    assert!(
        !allowed(&world, &policies, LEE, WRITE, PLAN),
        "comment only"
    );
    assert!(
        !allowed(&world, &policies, MIA, COMMENT, PLAN),
        "another org"
    );
}

#[test]
fn a_page_moved_under_another_takes_what_the_other_gives() {
    let share = policy(
        "doc-share-edit-3",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action in [Iam::Action::"document.read", Iam::Action::"document.write"],
            resource in Iam::Document::"grn:acme/iam/document/plan"
        );"#,
    );
    let before = world_with(PLAN);
    let policies = before.compose(&members(&[LEE]), std::slice::from_ref(&share));
    assert!(allowed(&before, &policies, LEE, WRITE, SUB), "under plan");

    let after = world_with(ACME);
    let policies = after.compose(&members(&[LEE]), &[share]);
    assert!(!allowed(&after, &policies, LEE, WRITE, SUB), "at the top");
    assert!(allowed(&after, &policies, LEE, WRITE, PLAN));
}

#[test]
fn tenant_isolation_keeps_a_share_inside_its_organization() {
    let world = world();
    let share = policy(
        "doc-share-view-9",
        r#"permit (
            principal == Iam::User::"grn:globex/iam/user/mia",
            action == Iam::Action::"document.read",
            resource in Iam::Document::"grn:acme/iam/document/plan"
        );"#,
    );
    let policies = world.compose(&members(&[MIA]), &[share]);
    assert!(!allowed(&world, &policies, MIA, READ, PLAN));
}

#[test]
fn on_a_page_listed_only_the_list_is_the_most_a_person_holds() {
    let world = world();
    let default = policy(
        "doc-default-edit-1",
        r#"permit (
            principal is Iam::User in Iam::OrgMembers::"grn:root/iam/org/acme",
            action in [Iam::Action::"document.read", Iam::Action::"document.comment",
                       Iam::Action::"document.write"],
            resource in Iam::Org::"grn:root/iam/org/acme"
        )
        unless { resource in Iam::OrgMembers::"grn:root/iam/org/acme" };"#,
    );
    let view = policy(
        "doc-share-view-1",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action in [Iam::Action::"document.read"],
            resource in Iam::Document::"grn:acme/iam/document/secret"
        );"#,
    );
    let listed = policy(
        "doc-listed-1",
        r#"forbid (principal, action, resource in Iam::Document::"grn:acme/iam/document/secret")
            unless { principal in Iam::Listing::"grn:acme/iam/listing/secret" };"#,
    );
    let policies = world.compose(&members(&[LEE]), &[default, view, listed]);

    assert!(allowed(&world, &policies, LEE, READ, SECRET));
    for action in [COMMENT, WRITE, MANAGE] {
        assert!(!allowed(&world, &policies, LEE, action, SECRET), "{action}");
    }
    assert!(
        allowed(&world, &policies, LEE, WRITE, PLAN),
        "a page not listed only keeps the default role"
    );
}

#[test]
fn on_a_page_listed_only_no_role_of_the_organization_adds_to_the_list() {
    let world = world();
    let view = policy(
        "doc-share-view-1",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action in [Iam::Action::"document.read"],
            resource in Iam::Document::"grn:acme/iam/document/secret"
        );"#,
    );
    let listed = policy(
        "doc-listed-1",
        r#"forbid (principal, action, resource in Iam::Document::"grn:acme/iam/document/secret")
            unless { principal in Iam::Listing::"grn:acme/iam/listing/secret" };"#,
    );
    let shared = [view, listed];
    for role in [Role::Owner, Role::Admin, Role::Member, Role::Worker] {
        let links = [link(role, RoleScope::Organization, LEE, ACME)];
        let policies = world.compose(&links, &shared);
        assert!(allowed(&world, &policies, LEE, READ, SECRET), "{role:?}");
        for action in [COMMENT, WRITE, MANAGE] {
            assert!(
                !allowed(&world, &policies, LEE, action, SECRET),
                "{role:?} {action}"
            );
        }
    }
    let owner = [link(Role::Owner, RoleScope::Organization, LEE, ACME)];
    let policies = world.compose(&owner, &shared);
    assert!(
        allowed(&world, &policies, LEE, MANAGE, PLAN),
        "a page not listed only is the owner's by their role"
    );
}
