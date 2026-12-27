//! Renaming, stopping and listing a stored policy, and reading the
//! writes of one (ADR-0456).

use sqlx::PgPool;
use tonic::{Code, Status};

use super::*;

impl Platform {
    async fn rename(
        &mut self,
        writer: Option<Named>,
        slug: &str,
        name: &str,
    ) -> Result<(), Status> {
        let request = self.request(pb::RenamePolicyRequest {
            writer: writer.and_then(subject),
            org: ACME.to_owned(),
            policy: policy_of(slug),
            name: name.to_owned(),
        });
        self.grpc.rename_policy(request).await?;
        Ok(())
    }

    async fn deactivate(&mut self, writer: Option<Named>, slug: &str) -> Result<(), Status> {
        let request = self.request(pb::DeactivatePolicyRequest {
            writer: writer.and_then(subject),
            org: ACME.to_owned(),
            policy: policy_of(slug),
        });
        self.grpc.deactivate_policy(request).await?;
        Ok(())
    }

    async fn writes_of(&mut self, slug: &str) -> Vec<pb::AuditRecord> {
        let request = self.request(pb::ListAuditRecordsRequest {
            writer: subject(OWEN),
            org: ACME.to_owned(),
            page_size: 0,
            page_token: String::new(),
            policy: policy_of(slug),
        });
        self.grpc
            .list_audit_records(request)
            .await
            .unwrap()
            .into_inner()
            .records
    }

    async fn listed(&mut self, slug: &str) -> pb::PolicySummary {
        self.list(Some(OWEN), ACME)
            .await
            .unwrap()
            .into_iter()
            .find(|policy| policy.policy == policy_of(slug))
            .unwrap()
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_is_renamed_and_stopped_and_both_are_recorded(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(ADA), "quiet", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service.activate(Some(ADA), "quiet").await.unwrap();

    service.rename(Some(ADA), "quiet", "hush").await.unwrap();
    service.rename(Some(ADA), "quiet", "hush").await.unwrap();
    service.deactivate(Some(ADA), "quiet").await.unwrap();
    service.deactivate(Some(ADA), "quiet").await.unwrap();

    let held = service.listed("quiet").await;
    assert_eq!(held.name, "hush");
    assert_eq!(held.status(), pb::PolicyStatus::Draft);
    assert_eq!(held.default_version, 1);
    let outcomes: Vec<String> = service
        .writes_of("quiet")
        .await
        .into_iter()
        .map(|record| record.outcome)
        .collect();
    assert_eq!(outcomes, ["deactivated", "renamed", "activated", "created"]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_asks_the_right_of_the_kind_and_spares_the_platforms_own(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "watch", permit(LEE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "watch").await.unwrap();
    service
        .create(None, LEE_ADMIN, role_link(Role::Admin, LEE))
        .await
        .unwrap();
    service.activate(None, LEE_ADMIN).await.unwrap();

    for (writer, slug) in [
        // Only an owner writes a permit.
        (Some(ADA), "watch"),
        // A member writes nothing.
        (Some(LEE), "watch"),
        // Another organization's writer.
        (Some(GIL), "watch"),
        // What the platform wrote is nobody's to change.
        (Some(OWEN), LEE_ADMIN),
        (None, "watch"),
    ] {
        let renamed = service.rename(writer, slug, "other").await;
        assert!(renamed.is_err(), "{writer:?} renamed {slug}");
        let stopped = service.deactivate(writer, slug).await;
        assert!(stopped.is_err(), "{writer:?} stopped {slug}");
    }
    for slug in ["watch", LEE_ADMIN] {
        let held = service.listed(slug).await;
        assert_ne!(held.name, "other");
        assert_eq!(held.status(), pb::PolicyStatus::Active);
    }
    refused(
        service.rename(Some(OWEN), "watch", "").await,
        Code::InvalidArgument,
    );
    refused(service.deactivate(Some(OWEN), "none").await, Code::NotFound);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_list_says_what_each_default_version_says_and_who_wrote_it(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "quiet", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service
        .create(None, LEE_ADMIN, role_link(Role::Admin, LEE))
        .await
        .unwrap();
    let first = service.listed("quiet").await;
    assert_eq!(first.body, Some(guardrail(NO_ONE_READS_BOT)));
    assert_eq!(first.updated_by, OWEN.1);

    service
        .append(Some(ADA), "quiet", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();

    let appended = service.listed("quiet").await;
    assert_eq!(appended.body, first.body, "the default has not moved");
    assert_eq!(appended.updated_by, OWEN.1);
    let at = |policy: &pb::PolicySummary| {
        let at = policy.updated_at.expect("when it changed");
        (at.seconds, at.nanos)
    };
    assert!(at(&appended) > at(&first));
    assert_eq!(service.listed(LEE_ADMIN).await.updated_by, "");
}
