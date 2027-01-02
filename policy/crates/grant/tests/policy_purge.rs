//! An uninstall's purge of the policies naming an installation or its
//! instances (ADR-0192 decision 4), against Postgres: `make -C policy
//! stack-up suites`.

#![cfg(test)]

mod fixture;

use audit::Origin;
use decision::OrgGrn;
use fixture::*;
use grant::{Body, NewPolicy, PolicyStore};
use sqlx::PgPool;

const INSTALLATION: Named = (
    "Iam::Installation",
    "grn:acme/iam/installation/garam-bot-connector",
);
const INSTANCE: Named = ("Iam::Instance", "grn:acme/iam/instance/5f60710a1b2c3d4e");
const OTHER_INSTALLATION: Named = ("Iam::Installation", "grn:acme/iam/installation/deployer");

/// A `forbid` of reading `resource`, a guardrail naming it in its scope.
fn no_reading(resource: Named) -> String {
    format!(
        r#"forbid (principal, action == Iam::Action::"installation.read", resource == {}::"{}");"#,
        resource.0, resource.1
    )
}

fn policy(grn: &str, body: Body) -> NewPolicy<'_> {
    NewPolicy {
        grn,
        name: "p",
        body,
        created_by: OWNER.1,
    }
}

fn store(pool: PgPool) -> PolicyStore {
    PolicyStore::new(pool).acting(Origin {
        service: "platform".into(),
        subject: Some(ADMIN.1.into()),
        actor: None,
        askers: Vec::new(),
        part_of_change: None,
        undoes: None,
    })
}

/// Every policy naming the installation or its instance goes, whoever
/// wrote it and wherever it names it: in a guardrail's scope, in a
/// guardrail's condition, in a permit's scope, and in a version that is
/// not the default, since a rollback would make it decide again. A
/// policy naming another installation, and one naming neither, are the
/// controls, and each removal is recorded as the actor's.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_purge_takes_every_policy_naming_the_entities_and_no_other(pool: PgPool) {
    let world = World::new();
    let right = world.owner_right().await;
    let store = store(pool.clone());
    let org = OrgGrn::new(ACME);
    sqlx::query(
        "INSERT INTO entities (entity_type, entity_id, sequence, document)
         VALUES ('Iam::Org', $1, 1, '{}'::jsonb)",
    )
    .bind(ACME)
    .execute(&pool)
    .await
    .unwrap();

    let guardrail = |source: &str| Body::guardrail(&world.engine, &org, source).unwrap();
    let in_scope = "grn:acme/iam/policy/a-scope";
    let in_condition = "grn:acme/iam/policy/b-condition";
    let a_permit = "grn:acme/iam/policy/c-permit";
    let in_a_later_version = "grn:acme/iam/policy/d-later";
    let another = "grn:acme/iam/policy/e-another";
    let neither = "grn:acme/iam/policy/f-neither";
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(in_scope, guardrail(&no_reading(INSTALLATION))))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(
            in_condition,
            guardrail(&format!(
                r#"forbid (principal, action == Iam::Action::"instance.read", resource)
                   when {{ resource == {}::"{}" }};"#,
                INSTALLATION.0, INSTALLATION.1
            )),
        ))
        .await
        .unwrap();
    let permit = format!(
        r#"permit (principal == {}::"{}", action == Iam::Action::"installation.read", resource == {}::"{}");"#,
        OWNER.0, OWNER.1, INSTALLATION.0, INSTALLATION.1
    );
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(
            a_permit,
            Body::permit(&world.engine, &right, &permit).unwrap(),
        ))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(
            in_a_later_version,
            guardrail(&no_reading(OTHER_INSTALLATION)),
        ))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .append_version(
            in_a_later_version,
            &guardrail(&no_reading(INSTALLATION)),
            OWNER.1,
        )
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(another, guardrail(&no_reading(OTHER_INSTALLATION))))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(neither, guardrail(&no_reading(ORG))))
        .await
        .unwrap();

    let purged = store
        .begin(&org)
        .await
        .unwrap()
        .purge(&[uid(INSTALLATION), uid(INSTANCE)], None, &[])
        .await
        .unwrap();

    assert_eq!(
        purged,
        [in_scope, in_condition, a_permit, in_a_later_version]
    );
    let left: Vec<String> = store
        .list(&org)
        .await
        .unwrap()
        .into_iter()
        .map(|summary| summary.grn)
        .collect();
    assert_eq!(left, [another, neither], "the controls stand");
    let recorded: Vec<(String, String)> = sqlx::query_as(
        "SELECT subject, outcome FROM audit_records
         WHERE outcome = 'removed' ORDER BY policy_ids",
    )
    .fetch_all(&pool)
    .await
    .unwrap();
    assert_eq!(recorded.len(), 4, "{recorded:?}");
    assert!(
        recorded.iter().all(|(subject, _)| subject == ADMIN.1),
        "each removal is the actor's: {recorded:?}"
    );

    assert!(
        store
            .begin(&org)
            .await
            .unwrap()
            .purge(&[uid(INSTALLATION)], None, &[])
            .await
            .unwrap()
            .is_empty(),
        "a second purge finds nothing"
    );
}

/// A purge reads only its own organization's policies: another
/// organization's policy is never judged, whatever it names.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_purge_reads_only_its_organizations_policies(pool: PgPool) {
    let world = World::new();
    let store = store(pool);
    let globex = OrgGrn::new(GLOBEX);
    let theirs = "grn:globex/iam/policy/theirs";
    let globex_installation: Named = (
        "Iam::Installation",
        "grn:globex/iam/installation/garam-bot-connector",
    );
    store
        .begin(&globex)
        .await
        .unwrap()
        .create(policy(
            theirs,
            Body::guardrail(&world.engine, &globex, &no_reading(globex_installation)).unwrap(),
        ))
        .await
        .unwrap();

    let purged = store
        .begin(&OrgGrn::new(ACME))
        .await
        .unwrap()
        .purge(&[uid(globex_installation)], None, &[])
        .await
        .unwrap();
    assert!(purged.is_empty());
    assert_eq!(store.list(&globex).await.unwrap().len(), 1);
}

/// A purge within a prefix judges only the policies whose identifier
/// opens with it: an install takes back an earlier incarnation's
/// `permit`s and leaves a guardrail a person wrote naming the
/// installation, which the same purge without the prefix takes.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_purge_within_a_prefix_judges_only_the_policies_under_it(pool: PgPool) {
    let world = World::new();
    let store = store(pool);
    let org = OrgGrn::new(ACME);
    let guardrail = |source: &str| Body::guardrail(&world.engine, &org, source).unwrap();
    let earlier = "grn:acme/iam/policy/install-0d1e-0";
    let persons = "grn:acme/iam/policy/p-0123";
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(earlier, guardrail(&no_reading(INSTALLATION))))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(policy(persons, guardrail(&no_reading(INSTALLATION))))
        .await
        .unwrap();

    let purged = store
        .begin(&org)
        .await
        .unwrap()
        .purge(&[uid(INSTALLATION)], Some("install-"), &[])
        .await
        .unwrap();
    assert_eq!(purged, [earlier]);

    let purged = store
        .begin(&org)
        .await
        .unwrap()
        .purge(&[uid(INSTALLATION)], None, &[])
        .await
        .unwrap();
    assert_eq!(purged, [persons], "the control: without the prefix it goes");
}

/// What a purge may not take in passing: a guardrail that names what is
/// deleted and is on somebody else. One on what is deleted goes with it,
/// and so does every `permit`.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_guardrails_that_only_name_what_is_deleted_are_told_apart(pool: PgPool) {
    let world = World::new();
    let store = store(pool);
    let org = OrgGrn::new(ACME);
    let guardrail = |source: &str| Body::guardrail(&world.engine, &org, source).unwrap();
    let named = "grn:acme/iam/policy/named";
    let on_it = "grn:acme/iam/policy/on-it";
    let on_it_too = format!(
        r#"forbid (principal == Iam::Installation::"{}", action == Iam::Action::"org.read", resource);"#,
        INSTALLATION.1
    );
    for (grn, body) in [
        (named, guardrail(&no_reading(INSTALLATION))),
        (on_it, guardrail(&on_it_too)),
    ] {
        store
            .begin(&org)
            .await
            .unwrap()
            .create(policy(grn, body))
            .await
            .unwrap();
    }

    let mut write = store.begin(&org).await.unwrap();
    let naming = write
        .naming_forbids(&[uid(INSTALLATION)], None)
        .await
        .unwrap();
    let told: Vec<&str> = naming.iter().map(|summary| summary.grn.as_str()).collect();
    assert_eq!(told, [named]);
    let purged = write
        .purge(&[uid(INSTALLATION)], None, &naming)
        .await
        .unwrap();
    assert_eq!(purged, [on_it], "the spared one stays");
}
