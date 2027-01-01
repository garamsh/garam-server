//! A write is decided and stored in one transaction, under the lock of
//! its organization (ADR-0473 decision 6).

use entity::hold_orgs;

use super::*;

/// Returns once a session waits for an advisory lock of this database,
/// and fails where none does.
async fn waiting(pool: &PgPool) {
    let seen = async {
        loop {
            let waits: bool = sqlx::query_scalar(
                "SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_database d ON d.oid = l.database
                                WHERE d.datname = current_database()
                                  AND l.locktype = 'advisory' AND NOT l.granted)",
            )
            .fetch_one(pool)
            .await
            .unwrap();
            if waits {
                return;
            }
            tokio::time::sleep(std::time::Duration::from_millis(10)).await;
        }
    };
    tokio::time::timeout(std::time::Duration::from_secs(20), seen)
        .await
        .expect("a session waits for the lock");
}

/// Ada, an administrator, links kim's role while `change` is made of
/// the organization under its lock and not committed yet.
async fn linked_during(pool: &PgPool, slug: &'static str, change: &str) -> Result<(), Code> {
    let mut platform = platform(pool.clone()).await;
    let mut held = pool.begin().await.unwrap();
    hold_orgs(&mut held, [&OrgGrn::new(ACME)]).await.unwrap();
    sqlx::raw_sql(sqlx::AssertSqlSafe(change.to_owned()))
        .execute(&mut *held)
        .await
        .unwrap();
    let write = tokio::spawn(async move {
        platform
            .create(Some(ADA), slug, role_link(Role::Admin, KIM))
            .await
    });
    waiting(pool).await;
    held.commit().await.unwrap();
    write.await.unwrap().map_err(|status| status.code())
}

async fn stands(pool: &PgPool, slug: &str) -> bool {
    sqlx::query_scalar("SELECT EXISTS (SELECT 1 FROM policies WHERE grn = $1)")
        .bind(policy_of(slug))
        .fetch_one(pool)
        .await
        .unwrap()
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_writer_whose_right_ends_before_the_write_is_stored_is_refused(pool: PgPool) {
    seed(&pool).await;

    let allowed = linked_during(&pool, "unchanged", "SELECT 1").await;
    let no_member = linked_during(
        &pool,
        "no-member",
        "DELETE FROM entity_references WHERE entity_id = 'grn:acme/iam/user/ada';
         UPDATE entities SET document = NULL WHERE entity_id = 'grn:acme/iam/user/ada'",
    )
    .await;

    assert_eq!(allowed, Ok(()));
    assert_eq!(no_member, Err(Code::PermissionDenied));
    assert!(stands(&pool, "unchanged").await);
    assert!(!stands(&pool, "no-member").await);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_writer_whose_role_ends_before_the_write_is_stored_is_refused(pool: PgPool) {
    seed(&pool).await;

    let no_role = linked_during(
        &pool,
        "no-role",
        "DELETE FROM policies WHERE grn = 'grn:acme/iam/policy/ada'",
    )
    .await;

    assert_eq!(no_role, Err(Code::PermissionDenied));
    assert!(!stands(&pool, "no-role").await);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_that_cannot_have_the_lock_is_unavailable_and_stores_nothing(pool: PgPool) {
    seed(&pool).await;
    let mut platform = platform(pool.clone()).await;
    let mut held = pool.begin().await.unwrap();
    hold_orgs(&mut held, [&OrgGrn::new(ACME)]).await.unwrap();

    let refused = platform
        .create(Some(ADA), "late", role_link(Role::Member, KIM))
        .await;

    assert_eq!(refused.unwrap_err().code(), Code::Unavailable);
    held.commit().await.unwrap();
    assert!(!stands(&pool, "late").await);
}
