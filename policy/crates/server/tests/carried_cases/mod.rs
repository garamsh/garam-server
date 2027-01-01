//! A write that rests on a change of the organization the service was
//! not told of is answered at once that the service is behind (ADR-0473
//! decision 7).

use super::*;

impl Platform {
    /// Says how far the service was told of each organization, and answers
    /// those it was told more of before.
    async fn carried(&mut self, orgs: &[(&str, i64)]) -> Result<Vec<(String, i64)>, Code> {
        let orgs = orgs
            .iter()
            .map(|(org, number)| pb::OrgCarried {
                org: (*org).to_owned(),
                number: *number,
            })
            .collect();
        let request = self.request(pb::RecordCarriedRequest { orgs });
        let done = self.grpc.record_carried(request).await;
        done.map(|answer| {
            let ahead = answer.into_inner().ahead.into_iter();
            ahead.map(|held| (held.org, held.number)).collect()
        })
        .map_err(|status| status.code())
    }

    /// Whether a write of ada's that rests on the change numbered
    /// `needs` is stored: `false` where the service says it is behind.
    async fn stores(&mut self, needs: i64, slug: &str) -> bool {
        self.needs = needs;
        let body = role_link(Role::Member, KIM);
        let done = self.create(Some(ADA), slug, body).await;
        self.needs = 0;
        made(done)
    }
}

/// Whether the write was made. It is not where the service says it is
/// behind, and any other refusal fails the test.
fn made<T>(done: Result<T, tonic::Status>) -> bool {
    let Err(status) = done else { return true };
    assert_eq!(status.code(), Code::FailedPrecondition, "{status}");
    let details = String::from_utf8_lossy(status.details()).into_owned();
    assert!(details.contains("BEHIND"), "{details}");
    false
}

async fn records(pool: &PgPool) -> i64 {
    sqlx::query_scalar("SELECT count(*) FROM audit_records")
        .fetch_one(pool)
        .await
        .unwrap()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn every_write_that_comes_before_what_it_rests_on_is_refused_and_stores_nothing(
    pool: PgPool,
) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let body = || role_link(Role::Member, KIM);
    service.create(Some(ADA), "kept", body()).await.unwrap();
    service.append(Some(ADA), "kept", body()).await.unwrap();
    service.carried(&[(ACME, 6)]).await.unwrap();
    let before = records(&pool).await;

    for told in [false, true] {
        if told {
            assert_eq!(records(&pool).await, before);
            service.carried(&[(ACME, 7)]).await.unwrap();
        }
        service.needs = 7;
        let answers = [
            (
                "create",
                made(service.create(Some(ADA), "new", body()).await),
            ),
            (
                "append",
                made(service.append(Some(ADA), "kept", body()).await),
            ),
            ("activate", made(service.activate(Some(ADA), "kept").await)),
            (
                "roll back",
                made(service.roll_back(Some(ADA), "kept", 1).await),
            ),
            (
                "rename",
                made(service.rename(Some(ADA), "kept", "Kim").await),
            ),
            (
                "deactivate",
                made(service.deactivate(Some(ADA), "kept").await),
            ),
            ("delete", made(service.delete(Some(ADA), "kept").await)),
        ];
        for (write, stored) in answers {
            assert_eq!(stored, told, "{write}");
        }
    }
}

/// Who is no member as the service holds it is not told so while it is
/// behind: the change it lacks may be the one that made them one.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn nothing_is_decided_of_a_write_while_the_service_is_behind(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let before = records(&pool).await;

    service.needs = 1;
    let of_a_stranger = service
        .create(Some(LEE), "links", role_link(Role::Admin, KIM))
        .await;

    assert!(!made(of_a_stranger));
    assert_eq!(records(&pool).await, before, "a denial is recorded");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn how_far_the_service_was_told_never_goes_back_and_is_each_organizations_own(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    let fresh = service.carried(&[(ACME, 5), (GLOBEX, 9)]).await;
    assert_eq!(fresh, Ok(Vec::new()));
    let behind = service.carried(&[(ACME, 3), (GLOBEX, 9), (ACME, 4)]).await;
    assert_eq!(behind, Ok(vec![(ACME.to_owned(), 5)]));

    assert!(service.stores(5, "at-5").await);
    assert!(!service.stores(6, "at-6").await);
    assert!(service.stores(0, "on-nothing").await);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_platform_alone_says_how_far_the_service_was_told(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let mut other = as_caller(pool, CODEHUB).await;

    assert_eq!(
        other.carried(&[(ACME, 9)]).await,
        Err(Code::PermissionDenied)
    );
    assert_eq!(
        service.carried(&[(ACME, 0)]).await,
        Err(Code::InvalidArgument)
    );
    assert_eq!(
        service.carried(&[("acme", 9)]).await,
        Err(Code::InvalidArgument)
    );
    assert_eq!(
        service.carried(&vec![(ACME, 9); 1001]).await,
        Err(Code::InvalidArgument)
    );
    service.needs = -1;
    refused(
        service
            .create(Some(ADA), "kim", role_link(Role::Member, KIM))
            .await,
        Code::InvalidArgument,
    );
    assert!(!service.stores(1, "at-1").await);
}
