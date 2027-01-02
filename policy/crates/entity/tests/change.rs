//! An entity reaches the store only as the schema admits it.

#![cfg(test)]

use std::str::FromStr;

use cedar_policy::{EntityId, EntityTypeName, EntityUid};
use decision::Engine;
use entity::{EntityChange, Error, Upsert};

const ACME: &str = "grn:root/iam/org/acme";
const ENG: &str = "grn:acme/iam/group/eng";

fn uid(entity_type: &str, id: &str) -> EntityUid {
    EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(entity_type).unwrap(),
        EntityId::new(id),
    )
}

fn change(
    uid: EntityUid,
    org: Option<EntityUid>,
    parents: Vec<EntityUid>,
) -> Result<EntityChange, Error> {
    EntityChange::upsert(
        &Engine::load().unwrap(),
        uid,
        1,
        Upsert {
            org,
            parents,
            ..Upsert::default()
        },
    )
}

fn acme() -> Option<EntityUid> {
    Some(uid("Iam::Org", ACME))
}

#[test]
fn a_resource_without_its_organization_is_refused() {
    let team = uid("Iam::Team", ENG);

    let refused = change(team.clone(), None, vec![uid("Iam::Org", ACME)]);
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");

    let control = change(team, acme(), vec![uid("Iam::Org", ACME)]);
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn a_team_inside_a_team_is_refused() {
    let team = uid("Iam::Team", ENG);
    let other = uid("Iam::Team", "grn:acme/iam/group/web");

    let refused = change(team.clone(), acme(), vec![other]);
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");

    let control = change(team, acme(), vec![uid("Iam::Org", ACME)]);
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn a_team_inside_an_organizations_members_is_refused() {
    let team = uid("Iam::Team", ENG);

    let refused = change(team.clone(), acme(), vec![uid("Iam::OrgMembers", ACME)]);
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");

    let control = change(team, acme(), vec![uid("Iam::Org", ACME)]);
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn a_type_the_schema_does_not_name_is_refused() {
    let service = uid("Service", "grn:acme/iam/installation/codehub");

    let refused = change(service, None, vec![]);
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");

    let control = change(uid("Iam::OrgMembers", ACME), None, vec![]);
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn an_organization_carries_itself_and_its_own_members() {
    let engine = Engine::load().unwrap();
    let org = uid("Iam::Org", ACME);
    let members = uid("Iam::OrgMembers", ACME);
    let globex = "grn:root/iam/org/globex";
    let upsert = |org_attr: &EntityUid, members_attr: &EntityUid| {
        EntityChange::upsert(
            &engine,
            org.clone(),
            1,
            Upsert {
                org: Some(org_attr.clone()),
                members: Some(members_attr.clone()),
                ..Upsert::default()
            },
        )
    };

    let refused = upsert(&uid("Iam::Org", globex), &members);
    assert!(matches!(refused, Err(Error::OrgNotItself)), "{refused:?}");
    let refused = upsert(&org, &uid("Iam::OrgMembers", globex));
    assert!(matches!(refused, Err(Error::OrgNotItself)), "{refused:?}");

    let control = upsert(&org, &members);
    assert!(control.is_ok(), "{control:?}");
}

fn put(uid: EntityUid, upsert: Upsert) -> Result<EntityChange, Error> {
    EntityChange::upsert(&Engine::load().unwrap(), uid, 1, upsert)
}

fn operator(operations: &[&str]) -> Upsert {
    Upsert {
        org: acme(),
        parents: vec![uid("Iam::OrgMembers", ACME), uid("Iam::Org", ACME)],
        operations: operations.iter().map(ToString::to_string).collect(),
        ..Upsert::default()
    }
}

#[test]
fn an_operator_states_the_operations_its_delegation_holds() {
    let hosting = uid("Iam::Operator", "grn:acme/iam/operator/hosting");

    let held = put(hosting.clone(), operator(&["iam:bot.activate"]));
    assert!(held.is_ok(), "{held:?}");

    let wire_form = put(hosting.clone(), operator(&["bot.activate"]));
    assert!(
        matches!(wire_form, Err(Error::NotDelegable(_))),
        "{wire_form:?}"
    );
    let refused = put(hosting, operator(&["iam:bot.read"]));
    assert!(
        matches!(refused, Err(Error::NotDelegable(ref name)) if name == "iam:bot.read"),
        "{refused:?}"
    );
}

#[test]
fn operations_belong_to_an_operator_alone() {
    let bot = uid("Iam::Bot", "grn:acme/iam/bot/bot");
    let with = |operations: Vec<String>| Upsert {
        org: acme(),
        parents: vec![uid("Iam::OrgMembers", ACME)],
        operations,
        ..Upsert::default()
    };

    let refused = put(bot.clone(), with(vec!["iam:bot.activate".to_owned()]));
    assert!(
        matches!(refused, Err(Error::Attribute("operations"))),
        "{refused:?}"
    );
    let control = put(bot, with(vec![]));
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn an_agent_is_refused_as_the_bot_it_was_renamed_to_is_not() {
    let members = vec![uid("Iam::OrgMembers", ACME), uid("Iam::Org", ACME)];

    let refused = change(
        uid("Iam::Agent", "grn:acme/iam/agent/bot"),
        acme(),
        members.clone(),
    );
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");

    let control = change(uid("Iam::Bot", "grn:acme/iam/bot/bot"), acme(), members);
    assert!(control.is_ok(), "{control:?}");
}

#[test]
fn an_owner_belongs_to_a_bot_alone_and_is_a_user() {
    let lee = uid("Iam::User", "grn:acme/iam/user/lee");
    let with = |owner: Option<EntityUid>| Upsert {
        org: acme(),
        parents: vec![uid("Iam::OrgMembers", ACME)],
        owner,
        ..Upsert::default()
    };

    let bot = uid("Iam::Bot", "grn:acme/iam/bot/bot");
    let control = put(bot.clone(), with(Some(lee.clone())));
    assert!(control.is_ok(), "{control:?}");
    let none = put(bot.clone(), with(None));
    assert!(none.is_ok(), "{none:?}");
    // The organization is no owner: a bot of its own carries none.
    let refused = put(bot, with(Some(uid("Iam::Org", ACME))));
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");
    let refused = put(uid("Iam::Team", ENG), with(Some(lee)));
    assert!(
        matches!(refused, Err(Error::Attribute("owner"))),
        "{refused:?}"
    );
}

#[test]
fn an_author_belongs_to_a_page_alone_and_is_a_user() {
    let lee = uid("Iam::User", "grn:acme/iam/user/lee");
    let with = |author: Option<EntityUid>| Upsert {
        org: acme(),
        parents: vec![uid("Iam::Org", ACME)],
        author,
        ..Upsert::default()
    };

    let page = uid("Iam::Document", "grn:acme/iam/document/plan");
    let control = put(page.clone(), with(Some(lee.clone())));
    assert!(control.is_ok(), "{control:?}");
    let none = put(page.clone(), with(None));
    assert!(none.is_ok(), "{none:?}");
    // The platform names who answers for a bot, and never the bot.
    let bot = uid("Iam::Bot", "grn:acme/iam/bot/bot");
    let refused = put(page, with(Some(bot)));
    assert!(matches!(refused, Err(Error::Refused(_))), "{refused:?}");
    for other in [
        uid("Iam::Team", ENG),
        uid("Iam::Bot", "grn:acme/iam/bot/bot"),
        uid("Iam::Listing", "grn:acme/iam/listing/plan-view"),
    ] {
        let refused = put(other, with(Some(lee.clone())));
        assert!(
            matches!(refused, Err(Error::Attribute("author"))),
            "{refused:?}"
        );
    }
}
