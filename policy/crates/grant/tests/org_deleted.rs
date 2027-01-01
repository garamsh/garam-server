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
        .begin(&org)
        .await
        .unwrap()
        .create(NewPolicy {
            grn,
            name: "p",
            body: body(),
            created_by: OWNER.1,
        })
        .await?;
    store
        .begin(&org)
        .await
        .unwrap()
        .append_version(grn, &body(), OWNER.1)
        .await?;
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

/// The migration leaves a deleted organization no policy, and another
/// one its own.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_migration_leaves_no_policy_of_an_organization_that_is_deleted(pool: PgPool) {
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

/// A write waits for a deletion that holds the organization before it
/// locks a policy, so neither waits for the other, and finds the policy
/// gone.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_takes_the_organization_before_its_policy(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let engine = Engine::load().unwrap();
    for write in ["append", "roll back", "activate", "delete", "purge"] {
        let acme = format!("grn:root/iam/org/{}", write.replace(' ', "-"));
        let grn = format!("grn:{}/iam/policy/p", write.replace(' ', "-"));
        hold(&pool, &acme).await;
        written(&store, &acme, &grn).await.unwrap();
        let mut deletion = pool.begin().await.unwrap();
        sqlx::query("SELECT 1 FROM entities WHERE entity_id = $1 FOR UPDATE")
            .bind(&acme)
            .execute(&mut *deletion)
            .await
            .unwrap();

        let writing = tokio::spawn({
            let (store, org, grn) = (store.clone(), OrgGrn::new(&acme), grn.clone());
            let body = Body::guardrail(&engine, &org, NO_READING).unwrap();
            async move {
                match write {
                    "append" => store
                        .begin(&org)
                        .await
                        .unwrap()
                        .append_version(&grn, &body, OWNER.1)
                        .await
                        .err(),
                    "roll back" => store
                        .begin(&org)
                        .await
                        .unwrap()
                        .roll_back(&grn, 1)
                        .await
                        .err(),
                    "activate" => store.begin(&org).await.unwrap().activate(&grn).await.err(),
                    "delete" => store.begin(&org).await.unwrap().delete(&grn).await.err(),
                    _ => {
                        let left = store
                            .begin(&org)
                            .await
                            .unwrap()
                            .purge(&[], None, &[])
                            .await
                            .unwrap();
                        assert!(left.is_empty(), "{left:?}");
                        None
                    }
                }
            }
        });
        waits_for_a_lock(&pool).await;
        sqlx::query("SELECT 1 FROM policies WHERE grn = $1 FOR UPDATE NOWAIT")
            .bind(&grn)
            .execute(&mut *deletion)
            .await
            .unwrap_or_else(|e| panic!("{write} holds the policy: {e}"));
        sqlx::query("UPDATE entities SET document = NULL, sequence = 2 WHERE entity_id = $1")
            .bind(&acme)
            .execute(&mut *deletion)
            .await
            .unwrap();
        deletion.commit().await.unwrap();

        let refused = writing.await.unwrap();
        if write != "purge" {
            assert!(
                matches!(
                    refused,
                    Some(Error::NotFound(_) | Error::NoSuchVersion { .. })
                ),
                "{write}: {refused:?}"
            );
        }
    }
    assert_eq!(left(&pool).await, (vec![], 0));
}

/// Returns once a backend of the test's database waits for a lock.
async fn waits_for_a_lock(pool: &PgPool) {
    for _ in 0..200 {
        let waiting: i64 = sqlx::query_scalar(
            "SELECT count(*) FROM pg_stat_activity
             WHERE datname = current_database() AND wait_event_type = 'Lock'",
        )
        .fetch_one(pool)
        .await
        .unwrap();
        if waiting > 0 {
            return;
        }
        tokio::time::sleep(std::time::Duration::from_millis(25)).await;
    }
    panic!("nothing waited");
}
