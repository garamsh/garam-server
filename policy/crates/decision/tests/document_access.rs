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
/// listed on the secret page with view; `sub_under` says where `sub` is.
fn world_with(sub_under: Named) -> World {
    listing(
        sub_under,
        &[(LEE, "secret", "view"), (KIM, "secret", "view")],
    )
}

/// The GRN of the listing of the principals a page's list gives a role.
fn listed(page: &str, role: &str) -> String {
    format!("grn:acme/iam/listing/{page}-{role}")
}

/// The fixture's directory with the pages above, each of `on` a
/// principal, a page whose list holds it and the role it has there.
fn listing(sub_under: Named, on: &[(Named, &str, &str)]) -> World {
    loaded(listing_directory(sub_under, on))
}

fn listing_directory(sub_under: Named, on: &[(Named, &str, &str)]) -> Value {
    let mut directory = directory();
    let entities = directory.as_array_mut().expect("a list of entities");
    for entry in entities.iter_mut() {
        let id = entry["uid"]["id"].as_str().unwrap_or_default().to_owned();
        for (who, page, role) in on {
            if id == who.1 {
                entry["parents"]
                    .as_array_mut()
                    .expect("parents")
                    .push(json!({"type": "Iam::Listing", "id": listed(page, role)}));
            }
        }
    }
    for page in ["plan", "sub", "secret"] {
        for role in [
            "view",
            "comment",
            "edit",
            "manage",
            "page-view",
            "page-comment",
            "page-edit",
        ] {
            entities.push(json!({
                "uid": {"type": "Iam::Listing", "id": listed(page, role)},
                "attrs": {"org": {"__entity": reference(ACME)}},
                "parents": [reference(ACME)],
            }));
        }
    }
    entities.extend([
        page(PLAN, ACME),
        page(SUB, sub_under),
        page(SECRET, ACME),
        page(HOME, ACME),
        page(MEMORY, HOME),
    ]);
    directory
}

fn loaded(directory: Value) -> World {
    let engine = decision::Engine::load().expect("the system tier loads");
    let entities = engine.entities(directory).expect("the directory conforms");
    World { engine, entities }
}

fn world() -> World {
    world_with(PLAN)
}

/// The forbid the platform writes for a page shared only to those
/// listed, as `listedForbid` in platform/internal/policyfeed/grpc words
/// it (`TestSendDocumentAccess_TheRestrictionIsTheForbidTheDecisionsRead`
/// holds the two together).
fn restricted(page: &str) -> cedar_policy::Policy {
    let of = |role: &str| format!("principal in Iam::Listing::\"{}\"", listed(page, role));
    policy(
        &format!("doc-listed-{page}"),
        &format!(
            r#"forbid (principal, action, resource in Iam::Document::"grn:acme/iam/document/{page}")
  unless {{ ({view} && !(action in [Iam::Action::"document.comment", Iam::Action::"document.write", Iam::Action::"document.manage"]))
    || ({comment} && !(action in [Iam::Action::"document.write", Iam::Action::"document.manage"]))
    || ({edit} && !(action in [Iam::Action::"document.manage"]))
    || {manage}
    || (resource == Iam::Document::"grn:acme/iam/document/{page}" && !(context has reach) && (({page_view} && !(action in [Iam::Action::"document.comment", Iam::Action::"document.write", Iam::Action::"document.manage"])) || ({page_comment} && !(action in [Iam::Action::"document.write", Iam::Action::"document.manage"])) || ({page_edit} && !(action in [Iam::Action::"document.manage"])))) }};"#,
            view = of("view"),
            comment = of("comment"),
            edit = of("edit"),
            manage = of("manage"),
            page_view = of("page-view"),
            page_comment = of("page-comment"),
            page_edit = of("page-edit"),
        ),
    )
}

/// The forbid of a page shared only to those listed that lets who wrote a
/// page under it keep that page (ADR-0507 decision 23).
fn narrowed(page: &str) -> cedar_policy::Policy {
    let text = restricted(page).to_string().replace(
        "unless { (",
        r#"unless { (resource has author && principal == resource.author && !(action in [Iam::Action::"document.manage"]) && !(context has reach))
    || ("#,
    );
    assert!(text.contains("resource.author"), "{text}");
    policy(&format!("doc-narrowed-{page}"), &text)
}

/// The one permit of an organization for who wrote a page (ADR-0507
/// decision 23).
fn authors() -> cedar_policy::Policy {
    policy(
        "doc-author-1",
        r#"permit (
            principal is Iam::User in Iam::OrgMembers::"grn:root/iam/org/acme",
            action in [Iam::Action::"document.read", Iam::Action::"document.comment",
                       Iam::Action::"document.write"],
            resource is Iam::Document in Iam::Org::"grn:root/iam/org/acme"
        ) when { resource has author && resource.author == principal }
          unless { context has reach };"#,
    )
}

/// The permit of a share of a page with a principal, the scope of whom is
/// `who`, by a role.
fn shared(who: &str, page: &str, role: &str) -> cedar_policy::Policy {
    let place = ROLES.iter().position(|r| *r == role).expect("a role");
    let actions: Vec<String> = [READ, COMMENT, WRITE, MANAGE][..=place]
        .iter()
        .map(|a| format!("Iam::Action::\"{}\"", a.trim_start_matches("iam:")))
        .collect();
    policy(
        &format!("doc-share-{role}-{page}-{}", who.len()),
        &format!(
            r#"permit ({who}, action in [{}], resource in Iam::Document::"grn:acme/iam/document/{page}");"#,
            actions.join(", ")
        ),
    )
}

/// The permit of a share of a page alone (garam ADR-0377).
fn shared_alone(who: &str, page: &str, role: &str) -> cedar_policy::Policy {
    let text = shared(who, page, role)
        .to_string()
        .replace("resource in", "resource ==")
        .replace(");", ") unless { context has reach };");
    policy(&format!("doc-page-{role}-{page}-{}", who.len()), &text)
}

const ROLES: [&str; 4] = ["view", "comment", "edit", "manage"];
const IS_LEE: &str = r#"principal == Iam::User::"grn:acme/iam/user/lee""#;
const IS_BOT: &str = r#"principal == Iam::Bot::"grn:acme/iam/bot/bot""#;
const IN_ENG: &str = r#"principal in Iam::Team::"grn:acme/iam/group/eng""#;

/// The strongest role whose actions `who` holds on a page, "" for none.
fn role(world: &World, policies: &Policies, who: Named, what: Named) -> &'static str {
    let mut held = "";
    for (action, role) in [READ, COMMENT, WRITE, MANAGE].into_iter().zip(ROLES) {
        if !allowed(world, policies, who, action, what) {
            break;
        }
        held = role;
    }
    held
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
    let listed = restricted("secret");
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
        vec![Reason::Policy(PolicyId::new("doc-listed-secret"))]
    );
    assert!(allowed(&world, &policies, PEER, READ, PLAN), "beside it");
}

/// Lee is given a task on a page under `plan` that is shared only with
/// kim, as `sub` stands with a page under it.
#[test]
fn a_share_of_a_page_alone_passes_its_list_and_reaches_nothing_beside_it() {
    let below: Named = ("Iam::Document", "grn:acme/iam/document/below");
    let world = |on: &[(Named, &str, &str)]| {
        let mut directory = listing_directory(PLAN, on);
        directory
            .as_array_mut()
            .expect("a list of entities")
            .push(page(below, SUB));
        loaded(directory)
    };
    let policies = |world: &World, more: &[cedar_policy::Policy]| {
        world.compose(
            &[],
            &[&[restricted("sub"), restricted("secret")], more].concat(),
        )
    };

    for given in ["view", "comment", "edit"] {
        let world = world(&[
            (KIM, "sub", "manage"),
            (LEE, "sub", &format!("page-{given}")),
        ]);
        let policies = policies(&world, &[shared_alone(IS_LEE, "sub", given)]);
        assert_eq!(role(&world, &policies, LEE, SUB), given, "the page itself");
        for (other, place) in [
            (below, "under it"),
            (PLAN, "above it"),
            (SECRET, "beside it"),
        ] {
            assert_eq!(role(&world, &policies, LEE, other), "", "{place}");
        }
    }

    // A share of what is above holds no more than the list gives.
    let world = world(&[(KIM, "sub", "manage"), (LEE, "sub", "page-view")]);
    let policies = policies(
        &world,
        &[
            shared_alone(IS_LEE, "sub", "view"),
            shared(IS_LEE, "plan", "edit"),
        ],
    );
    assert_eq!(role(&world, &policies, LEE, PLAN), "edit");
    assert_eq!(role(&world, &policies, LEE, SUB), "view");
    assert_eq!(role(&world, &policies, LEE, below), "");
}

/// A move and a deletion ask about the page with what is under it, which
/// a share of the page alone does not hold and a share of both does.
#[test]
fn a_share_of_a_page_alone_does_not_answer_for_the_page_with_what_is_under_it() {
    let whole = |world: &World, policies: &Policies, what: Named| {
        world
            .ask_in(policies, LEE, WRITE, what, json!({"reach": "under"}))
            .outcome
            == Outcome::Allow
    };
    let alone = shared_alone(IS_LEE, "sub", "edit");
    let listed = world_on(&[(LEE, "sub", "page-edit")]);
    for more in [vec![], vec![restricted("sub")]] {
        let policies = listed.compose(&[], &[std::slice::from_ref(&alone), &more[..]].concat());
        assert!(allowed(&listed, &policies, LEE, WRITE, SUB), "control");
        assert!(!whole(&listed, &policies, SUB));
    }

    // Held by another way as well, it is.
    let both = world_on(&[(LEE, "sub", "page-edit"), (LEE, "sub", "edit")]);
    let policies = both.compose(
        &[],
        &[
            restricted("sub"),
            alone.clone(),
            shared(IS_LEE, "sub", "edit"),
        ],
    );
    assert!(whole(&both, &policies, SUB));
    let above = both.compose(&[], &[alone, shared(IS_LEE, "plan", "edit")]);
    assert!(whole(&both, &above, SUB));
}

fn world_on(on: &[(Named, &str, &str)]) -> World {
    listing(PLAN, on)
}

/// A list above the page the task is on is not passed by its share.
#[test]
fn a_share_of_a_page_alone_does_not_pass_a_list_above_it() {
    let world = listing(
        SECRET,
        &[(KIM, "secret", "manage"), (LEE, "sub", "page-edit")],
    );
    let share = shared_alone(IS_LEE, "sub", "edit");
    let open = world.compose(&[], std::slice::from_ref(&share));
    assert_eq!(role(&world, &open, LEE, SUB), "edit");
    let shut = world.compose(&[], &[share, restricted("secret")]);
    assert_eq!(role(&world, &shut, LEE, SUB), "");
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
        );"#,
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
        );"#,
    );
    let view = policy(
        "doc-share-view-1",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action in [Iam::Action::"document.read"],
            resource in Iam::Document::"grn:acme/iam/document/secret"
        );"#,
    );
    let listed = restricted("secret");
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
    let listed = restricted("secret");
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

/// ADR-0373 decision 2: whatever gives a principal a role, on a page above
/// the restricted one, on it or on one under it, the list caps it.
#[test]
fn no_share_above_on_or_under_a_restricted_page_exceeds_its_list() {
    // `sub` is under `plan`. The list of one gives lee view, and a share
    // of the other manage.
    let above = listing(PLAN, &[(LEE, "sub", "view")]);
    let policies = above.compose(
        &members(&[LEE]),
        &[
            restricted("sub"),
            shared(IS_LEE, "sub", "view"),
            shared(IS_LEE, "plan", "manage"),
        ],
    );
    assert_eq!(role(&above, &policies, LEE, PLAN), "manage", "the control");
    assert_eq!(role(&above, &policies, LEE, SUB), "view", "a share above");

    let under = listing(PLAN, &[(LEE, "plan", "view")]);
    let policies = under.compose(
        &members(&[LEE]),
        &[
            restricted("plan"),
            shared(IS_LEE, "plan", "view"),
            shared(IS_LEE, "sub", "manage"),
        ],
    );
    assert_eq!(role(&under, &policies, LEE, SUB), "view", "a share under");
    assert_eq!(role(&under, &policies, LEE, PLAN), "view");
}

/// Where restricted pages nest, the lowest list is the most there is, and
/// each role is held to it.
#[test]
fn the_lowest_of_the_lists_above_a_page_is_the_most_it_gives() {
    for (cap, name) in ROLES.into_iter().enumerate() {
        let world = listing(SECRET, &[(LEE, "secret", name), (LEE, "sub", "manage")]);
        let policies = world.compose(
            &members(&[LEE]),
            &[
                restricted("secret"),
                restricted("sub"),
                shared(IS_LEE, "secret", "manage"),
                shared(IS_LEE, "sub", "manage"),
            ],
        );
        assert_eq!(role(&world, &policies, LEE, SUB), ROLES[cap]);
        assert_eq!(role(&world, &policies, LEE, SECRET), ROLES[cap]);
    }
}

/// A person listed twice, by name and through a team, holds the higher
/// role of the two, and one who is listed by name alone their own.
#[test]
fn listed_by_name_and_through_a_team_the_higher_role_is_held() {
    let eng: Named = ("Iam::Team", "grn:acme/iam/group/eng");
    let world = listing(
        PLAN,
        &[
            (KIM, "secret", "view"),
            (eng, "secret", "edit"),
            (LEE, "secret", "comment"),
        ],
    );
    let everybody = r#"principal in Iam::OrgMembers::"grn:root/iam/org/acme""#;
    let policies = world.compose(
        &members(&[LEE, KIM]),
        &[restricted("secret"), shared(everybody, "secret", "manage")],
    );
    assert_eq!(role(&world, &policies, KIM, SECRET), "edit", "eng gives it");
    assert_eq!(role(&world, &policies, LEE, SECRET), "comment");
}

/// A bot is capped as a person is, by name and through its team.
#[test]
fn a_bot_is_held_to_the_list_as_a_person_is() {
    let world = listing(PLAN, &[(BOT, "plan", "view")]);
    let policies = world.compose(
        &[worker(BOT)],
        &[
            restricted("plan"),
            shared(IS_BOT, "sub", "edit"),
            shared(IN_ENG, "sub", "edit"),
        ],
    );
    assert_eq!(role(&world, &policies, BOT, SUB), "view");
    assert_eq!(role(&world, &policies, PEER, SUB), "", "not listed");
}

/// The cap is a forbid, so a permit an organization writes itself, on the
/// organization, passes it no more than a share does.
#[test]
fn a_permit_an_organization_writes_is_held_to_the_list() {
    let world = listing(PLAN, &[(LEE, "secret", "view")]);
    let own = policy(
        "acme-own",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action,
            resource in Iam::Org::"grn:root/iam/org/acme"
        );"#,
    );
    let policies = world.compose(&members(&[LEE]), &[own, restricted("secret")]);
    assert_eq!(role(&world, &policies, LEE, PLAN), "manage", "the control");
    assert_eq!(role(&world, &policies, LEE, SECRET), "view");
    assert_eq!(role(&world, &policies, PEER, SECRET), "", "not listed");
}

/// A page the service was never given, or was told is gone, is nobody's:
/// the platform withholds the page of a restriction the service refused.
#[test]
fn a_page_the_service_does_not_hold_is_denied_whoever_asks() {
    let world = world();
    let absent: Named = ("Iam::Document", "grn:acme/iam/document/absent");
    let policies = world.compose(
        &[link(Role::Owner, RoleScope::Organization, LEE, ACME)],
        &[shared(IS_LEE, "absent", "manage")],
    );
    assert_eq!(role(&world, &policies, LEE, PLAN), "manage", "the control");
    assert_eq!(role(&world, &policies, LEE, absent), "");
}

/// A page kim wrote under the one lee wrote, and one kim wrote beside it.
const BELOW: Named = ("Iam::Document", "grn:acme/iam/document/below");
const BESIDE: Named = ("Iam::Document", "grn:acme/iam/document/beside");

/// Kim alone is on the list of `secret`. Under it stand `sub`, which lee
/// wrote where `by_lee`, and the two pages kim wrote.
fn narrowed_directory(by_lee: bool) -> Value {
    let mut directory = listing_directory(SECRET, &[(KIM, "secret", "manage")]);
    let entities = directory.as_array_mut().expect("a list of entities");
    entities.extend([page(BELOW, SUB), page(BESIDE, SECRET)]);
    for entry in entities.iter_mut() {
        let id = entry["uid"]["id"].as_str().unwrap_or_default();
        let author = if id == SUB.1 && by_lee {
            LEE
        } else if id == BELOW.1 || id == BESIDE.1 {
            KIM
        } else {
            continue;
        };
        entry["attrs"]["author"] = json!({"__entity": reference(author)});
    }
    directory
}

#[test]
fn who_wrote_a_page_keeps_it_and_no_other_where_the_folder_is_narrowed() {
    let world = loaded(narrowed_directory(true));
    let links = members(&[LEE, KIM]);
    let policies = world.compose(&links, &[narrowed("secret"), authors()]);

    assert_eq!(role(&world, &policies, LEE, SUB), "edit", "and not manage");
    for (other, place) in [
        (SECRET, "the folder"),
        (BESIDE, "beside it"),
        (BELOW, "under it"),
    ] {
        assert_eq!(role(&world, &policies, LEE, other), "", "{place}");
    }
    assert_eq!(role(&world, &policies, BOT, SUB), "", "a bot wrote nothing");
    assert!(
        allowed(&world, &policies, KIM, READ, SUB),
        "kim is on the list"
    );

    // The forbid of before lets nobody by for having written a page.
    let before = world.compose(&links, &[restricted("secret"), authors()]);
    assert_eq!(role(&world, &before, LEE, SUB), "");
}

#[test]
fn a_page_that_names_no_author_is_kept_for_nobody() {
    let world = loaded(narrowed_directory(false));
    let policies = world.compose(&members(&[LEE]), &[narrowed("secret"), authors()]);

    assert_eq!(role(&world, &policies, LEE, SUB), "");
}

/// A move and a deletion take what is under the page along, which who
/// wrote the page alone does not decide on.
#[test]
fn who_wrote_a_page_does_not_answer_for_it_with_what_is_under_it() {
    let world = loaded(narrowed_directory(true));
    let whole = |policies: &Policies| {
        world
            .ask_in(policies, LEE, WRITE, SUB, json!({"reach": "under"}))
            .outcome
            == Outcome::Allow
    };
    let links = members(&[LEE]);

    let kept = world.compose(&links, &[narrowed("secret"), authors()]);
    assert!(allowed(&world, &kept, LEE, WRITE, SUB), "the control");
    assert!(!whole(&kept));
    // Each of the two holds to that alone: the permit where nothing is
    // narrowed, and the forbid where another permit gives the folder.
    assert!(!whole(&world.compose(&links, &[authors()])));
    let given = shared(IS_LEE, "secret", "edit");
    assert!(whole(&world.compose(&links, std::slice::from_ref(&given))));
    assert!(!whole(&world.compose(&links, &[narrowed("secret"), given])));
}

/// Managing is refused by the forbid too, whatever permit gives it.
#[test]
fn who_wrote_a_page_manages_it_by_no_permit_from_outside_the_list() {
    let world = loaded(narrowed_directory(true));
    let owner = [link(Role::Owner, RoleScope::Organization, LEE, ACME)];
    let open = world.compose(&owner, &[authors()]);
    assert_eq!(role(&world, &open, LEE, SUB), "manage", "the control");

    let policies = world.compose(&owner, &[narrowed("secret"), authors()]);
    assert_eq!(role(&world, &policies, LEE, SUB), "edit");
}

#[test]
fn who_left_the_organization_keeps_no_page_they_wrote() {
    let mut directory = narrowed_directory(true);
    for entry in directory.as_array_mut().expect("a list of entities") {
        if entry["uid"]["id"] == LEE.1 {
            entry["parents"]
                .as_array_mut()
                .expect("parents")
                .retain(|parent| parent["type"] != "Iam::OrgMembers");
        }
    }
    let world = loaded(directory);
    let policies = world.compose(&[], &[narrowed("secret"), authors()]);

    assert_eq!(role(&world, &policies, LEE, SUB), "");
}

#[test]
fn an_organizations_guardrail_holds_for_who_wrote_the_page() {
    let world = loaded(narrowed_directory(true));
    let guardrail = policy(
        "acme-guardrail",
        r#"forbid (
            principal,
            action == Iam::Action::"document.write",
            resource in Iam::Org::"grn:root/iam/org/acme"
        );"#,
    );
    let policies = world.compose(
        &members(&[LEE]),
        &[narrowed("secret"), authors(), guardrail],
    );

    assert_eq!(role(&world, &policies, LEE, SUB), "comment");
}
