//! Each write of a policy leaves its record in its own transaction
//! (ADR-0148 item 1), against Postgres: `make -C policy stack-up
//! suites`.

#![cfg(test)]

use std::str::FromStr;

use audit::{Origin, Recorder};
use cedar_policy::{EntityId, EntityTypeName, EntityUid};
use decision::{Engine, OrgGrn, Role, RoleScope};
use grant::{Body, Error, NewPolicy, PolicyStore};
use sqlx::PgPool;

const ACME: &str = "grn:root/iam/org/acme";
const GRANT: &str = "grn:acme/iam/policy/lee-member";
const LEE: &str = "grn:acme/iam/user/lee";

fn uid(entity_type: &str, id: &str) -> EntityUid {
    EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(entity_type).unwrap(),
        EntityId::new(id),
    )
}

fn role(role: Role) -> Body {
    Body::role_link(
        &Engine::load().unwrap(),
        &OrgGrn::new(ACME),
        role,
        RoleScope::Organization,
        uid("Iam::User", LEE),
        uid("Iam::Org", ACME),
    )
    .unwrap()
}

fn draft(body: Body) -> NewPolicy<'static> {
    NewPolicy {
        grn: GRANT,
        name: "lee",
        body,
        created_by: "grn:acme/iam/user/kim",
    }
}

fn store(pool: PgPool) -> PolicyStore {
    PolicyStore::new(pool).acting(Origin {
        service: "platform".into(),
        subject: Some("grn:acme/iam/user/kim".into()),
        actor: None,
        askers: Vec::new(),
        part_of_change: None,
        undoes: None,
    })
}

/// The organization's entity, which holds it for the record.
async fn hold(pool: &PgPool) {
    sqlx::query(
        "INSERT INTO entities (entity_type, entity_id, sequence, document)
         VALUES ('Iam::Org', $1, 1, '{}'::jsonb)",
    )
    .bind(ACME)
    .execute(pool)
    .await
    .unwrap();
}

/// The outcome, action and versions of each write, oldest first.
async fn written(pool: &PgPool) -> Vec<(String, String, Option<i32>, Option<i32>)> {
    let page = Recorder::new(pool.clone())
        .list(ACME, None, 100, None)
        .await
        .unwrap();
    page.records
        .into_iter()
        .rev()
        .map(|r| {
            (
                r.outcome.unwrap(),
                r.action.unwrap(),
                r.version_from,
                r.version_to,
            )
        })
        .collect()
}

fn entry(
    outcome: &str,
    action: &str,
    from: Option<i32>,
    to: Option<i32>,
) -> (String, String, Option<i32>, Option<i32>) {
    (outcome.into(), action.into(), from, to)
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn every_write_of_a_policy_leaves_its_record_and_a_read_leaves_none(pool: PgPool) {
    hold(&pool).await;
    let store = store(pool.clone());
    let org = OrgGrn::new(ACME);

    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &role(Role::Admin), "grn:acme/iam/user/kim")
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 2)
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    store.get(&org, GRANT).await.unwrap();
    store.list(&org).await.unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .delete(GRANT)
        .await
        .unwrap();

    assert_eq!(
        written(&pool).await,
        [
            entry("created", "iam:policy.link", None, Some(1)),
            entry("version-added", "iam:policy.link", None, Some(2)),
            entry("rolled-back", "iam:policy.link", Some(1), Some(2)),
            entry("activated", "iam:policy.link", None, Some(2)),
            entry("removed", "iam:policy.detach", None, None),
        ]
    );
    let page = Recorder::new(pool)
        .list(ACME, None, 100, None)
        .await
        .unwrap();
    assert!(
        page.records
            .iter()
            .all(|r| r.service.as_deref() == Some("platform"))
    );
    assert!(
        page.records
            .iter()
            .all(|r| r.resource.as_deref() == Some(GRANT))
    );
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_refused_write_leaves_no_record(pool: PgPool) {
    hold(&pool).await;
    let store = store(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let again = store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await;
    assert!(matches!(again, Err(Error::AlreadyExists(_))), "{again:?}");
    let missing = store
        .begin(&org)
        .await
        .unwrap()
        .activate("grn:acme/iam/policy/none")
        .await;
    assert!(missing.is_err());

    assert_eq!(
        written(&pool).await,
        [entry("created", "iam:policy.link", None, Some(1))]
    );
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_whose_record_cannot_be_written_is_not_made(pool: PgPool) {
    hold(&pool).await;
    let store = store(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();

    sqlx::query("ALTER TABLE audit_records ADD CONSTRAINT refuse CHECK (false) NOT VALID")
        .execute(&pool)
        .await
        .unwrap();

    let appended = store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &role(Role::Admin), "grn:acme/iam/user/kim")
        .await;
    assert!(matches!(appended, Err(Error::Record(_))), "{appended:?}");
    assert_eq!(store.versions(&org, GRANT).await.unwrap().len(), 1);
    let deleted = store.begin(&org).await.unwrap().delete(GRANT).await;
    assert!(matches!(deleted, Err(Error::Record(_))), "{deleted:?}");
    assert!(store.get(&org, GRANT).await.is_ok(), "the policy stays");
    let created = NewPolicy {
        grn: "grn:acme/iam/policy/other",
        ..draft(role(Role::Member))
    };
    assert!(matches!(
        store.begin(&org).await.unwrap().create(created).await,
        Err(Error::Record(_))
    ));
    assert_eq!(store.list(&org).await.unwrap().len(), 1);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn no_record_outlives_an_organization_and_one_not_held_gets_none(pool: PgPool) {
    let absent = store(pool.clone());
    let nobody = OrgGrn::new(ACME);
    absent
        .begin(&nobody)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    absent
        .begin(&nobody)
        .await
        .unwrap()
        .delete(GRANT)
        .await
        .unwrap();
    assert!(written(&pool).await.is_empty());
    assert_eq!(absent.unrecorded(), 2, "each write is counted");

    hold(&pool).await;
    let store = store(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    assert_eq!(written(&pool).await.len(), 1);
    assert_eq!(store.unrecorded(), 0);

    sqlx::query("UPDATE entities SET document = NULL WHERE entity_type = 'Iam::Org'")
        .execute(&pool)
        .await
        .unwrap();
    assert!(written(&pool).await.is_empty(), "the tombstone removed it");
    let late = store.begin(&org).await.unwrap().delete(GRANT).await;
    assert!(matches!(late, Err(Error::NotFound(_))), "{late:?}");
    assert!(
        written(&pool).await.is_empty(),
        "no record outlives the organization"
    );
}
