//! What a deleted organization leaves of its policies, against Postgres
//! (`make -C policy stack-up suites`): nothing, by migration 000010.

#![cfg(test)]

mod fixture;

use decision::{Engine, OrgGrn};
use fixture::*;
use grant::{Body, Error, NewPolicy, PolicyStore};
use sqlx::PgPool;

const NO_READING: &str =
    r#"forbid (principal, action == Iam::Action::"installation.read", resource);"#;
const UP: &str = include_str!("../../../migrations/000010_policies_forget_org.up.sql");
const DOWN: &str = include_str!("../../../migrations/000010_policies_forget_org.down.sql");

async fn hold(pool: &PgPool, org: &str) {
    sqlx::query(
        "INSERT INTO entities (entity_type, entity_id, sequence, document)
         VALUES ('Iam::Org', $1, 1, '{}'::jsonb)",
    )
    .bind(org)
    .execute(pool)
    .await
    .unwrap();
}

async fn tombstone(pool: &PgPool, org: &str) {
    sqlx::query(
        "UPDATE entities SET document = NULL, sequence = 2
         WHERE entity_type = 'Iam::Org' AND entity_id = $1",
    )
    .bind(org)
    .execute(pool)
    .await
    .unwrap();
}

/// Writes a guardrail of two versions in `org`.
async fn written(store: &PolicyStore, org: &str, grn: &str) -> Result<(), Error> {
    let org = OrgGrn::new(org);
    let engine = Engine::load().unwrap();
    let body = || Body::guardrail(&engine, &org, NO_READING).unwrap();
    store
        .create(NewPolicy {
            grn,
            org: &org,
            name: "p",
            body: body(),
            created_by: OWNER.1,
        })
        .await?;
    store.append_version(&org, grn, &body(), OWNER.1).await?;
    Ok(())
}

async fn left(pool: &PgPool) -> (Vec<String>, i64) {
    let policies = sqlx::query_scalar("SELECT grn FROM policies ORDER BY grn")
        .fetch_all(pool)
        .await
        .unwrap();
    let versions = sqlx::query_scalar("SELECT count(*) FROM policy_versions")
        .fetch_one(pool)
        .await
        .unwrap();
    (policies, versions)
}

const ACMES: &str = "grn:acme/iam/policy/p";
const GLOBEXS: &str = "grn:globex/iam/policy/p";

/// Every version of the policies of the organization goes with its
/// tombstone, those of another stay, and none is written afterwards.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_deleted_organization_leaves_no_policy_and_takes_no_new_one(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    hold(&pool, ACME).await;
    hold(&pool, GLOBEX).await;
    written(&store, ACME, ACMES).await.unwrap();
    written(&store, GLOBEX, GLOBEXS).await.unwrap();

    tombstone(&pool, ACME).await;

    assert_eq!(left(&pool).await, (vec![GLOBEXS.to_owned()], 2));
    let late = written(&store, ACME, ACMES).await;
    assert!(matches!(late, Err(Error::NotFound(_))), "{late:?}");
    assert_eq!(left(&pool).await, (vec![GLOBEXS.to_owned()], 2));
}

/// The migration takes the policies of an organization whose tombstone
/// was in before it, and of no other.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_migration_takes_the_policies_of_organizations_deleted_before_it(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    sqlx::raw_sql(DOWN).execute(&pool).await.unwrap();
    hold(&pool, ACME).await;
    hold(&pool, GLOBEX).await;
    written(&store, ACME, ACMES).await.unwrap();
    written(&store, GLOBEX, GLOBEXS).await.unwrap();
    tombstone(&pool, ACME).await;
    assert_eq!(left(&pool).await.1, 4, "the control: nothing went yet");

    sqlx::raw_sql(UP).execute(&pool).await.unwrap();

    assert_eq!(left(&pool).await, (vec![GLOBEXS.to_owned()], 2));
}
