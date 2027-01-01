//! Renaming, stopping and listing a stored policy, and reading the
//! writes of one (ADR-0456).

use sqlx::PgPool;
use tonic::{Code, Status};

use super::*;

const LEE_READS_POLICIES: &str = r#"permit (
    principal == Iam::User::"grn:acme/iam/user/lee",
    action == Iam::Action::"policy.read",
    resource == Iam::Org::"grn:root/iam/org/acme"
);"#;

impl Platform {
    pub(super) async fn rename(
        &mut self,
        writer: Option<Named>,
        slug: &str,
        name: &str,
    ) -> Result<(), Status> {
        let request = self.request(pb::RenamePolicyRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: writer.and_then(subject),
            org: ACME.to_owned(),
            policy: policy_of(slug),
            name: name.to_owned(),
            needs_carried: self.needs,
        });
        self.grpc.rename_policy(request).await?;
        Ok(())
    }

    pub(super) async fn deactivate(
        &mut self,
        writer: Option<Named>,
        slug: &str,
    ) -> Result<(), Status> {
        let request = self.request(pb::DeactivatePolicyRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: writer.and_then(subject),
            org: ACME.to_owned(),
            policy: policy_of(slug),
            needs_carried: self.needs,
        });
        self.grpc.deactivate_policy(request).await?;
        Ok(())
    }

    async fn writes_of(&mut self, slug: &str) -> Vec<pb::AuditRecord> {
        let request = self.request(pb::ListAuditRecordsRequest {
            actor: self.bot(),
            askers: self.askers(),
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
    let records = service.writes_of("quiet").await;
    let outcomes: Vec<&str> = records
        .iter()
        .map(|record| record.outcome.as_str())
        .collect();
    assert_eq!(outcomes, ["deactivated", "renamed", "activated", "created"]);
    let names: Vec<(&str, &str)> = records
        .iter()
        .map(|record| (record.name_from.as_str(), record.name_to.as_str()))
        .collect();
    assert_eq!(names, [("", ""), ("quiet", "hush"), ("", ""), ("", "")]);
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

    for (writer, slug, code) in [
        // Only an owner writes a permit.
        (Some(ADA), "watch", Code::PermissionDenied),
        // A member writes nothing.
        (Some(LEE), "watch", Code::PermissionDenied),
        // Another organization's writer.
        (Some(GIL), "watch", Code::PermissionDenied),
        // What the platform wrote is nobody's to change.
        (Some(OWEN), LEE_ADMIN, Code::PermissionDenied),
        (None, "watch", Code::PermissionDenied),
    ] {
        refused(service.rename(writer, slug, "other").await, code);
        refused(service.deactivate(writer, slug).await, code);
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

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_reader_stops_no_guardrail_and_a_stopped_one_decides_nothing(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "watch", permit(LEE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "watch").await.unwrap();
    service
        .create(Some(ADA), "quiet", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(ADA), "quiet").await.unwrap();

    // Lee reads policies by a permit and writes none.
    service
        .create(Some(OWEN), "reads", permit(LEE_READS_POLICIES))
        .await
        .unwrap();
    service.activate(Some(OWEN), "reads").await.unwrap();
    service.list(Some(LEE), ACME).await.unwrap();
    refused(
        service.deactivate(Some(LEE), "quiet").await,
        Code::PermissionDenied,
    );
    assert!(!service.asks(LEE, "iam:bot.watch", false).await);

    service.deactivate(Some(ADA), "quiet").await.unwrap();

    assert!(service.asks(LEE, "iam:bot.watch", false).await);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_reaches_no_policy_of_another_organization(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let theirs = "grn:globex/iam/policy/gil";

    for (org, code) in [
        (ACME, Code::InvalidArgument),
        (GLOBEX, Code::PermissionDenied),
    ] {
        let request = service.request(pb::RenamePolicyRequest {
            actor: service.bot(),
            askers: service.askers(),
            writer: subject(OWEN),
            org: org.to_owned(),
            policy: theirs.to_owned(),
            name: "other".to_owned(),
            needs_carried: 0,
        });
        refused(service.grpc.rename_policy(request).await, code);
        let request = service.request(pb::DeactivatePolicyRequest {
            actor: service.bot(),
            askers: service.askers(),
            writer: subject(OWEN),
            org: org.to_owned(),
            policy: theirs.to_owned(),
            needs_carried: 0,
        });
        refused(service.grpc.deactivate_policy(request).await, code);
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_role_link_is_changed_by_who_may_give_its_role(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(None, "boss", role_link(Role::Owner, KIM))
        .await
        .unwrap();
    service.activate(None, "boss").await.unwrap();

    // An administrator gives no owner role, so takes none back.
    refused(
        service.rename(Some(ADA), "boss", "other").await,
        Code::PermissionDenied,
    );
    refused(
        service.deactivate(Some(ADA), "boss").await,
        Code::PermissionDenied,
    );
    service.deactivate(Some(OWEN), "boss").await.unwrap();
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_records_of_one_policy_are_of_one_organization_and_name_their_actor(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(ADA), "quiet", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service.rename(Some(OWEN), "quiet", "hush").await.unwrap();

    let actors: Vec<(String, String)> = service
        .writes_of("quiet")
        .await
        .into_iter()
        .map(|record| (record.outcome, record.subject))
        .collect();
    assert_eq!(
        actors,
        [
            ("renamed".to_owned(), OWEN.1.to_owned()),
            ("created".to_owned(), ADA.1.to_owned()),
        ]
    );

    let request = service.request(pb::ListAuditRecordsRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(GIL),
        org: GLOBEX.to_owned(),
        page_size: 0,
        page_token: String::new(),
        policy: policy_of("quiet"),
    });
    let theirs = service.grpc.list_audit_records(request).await.unwrap();
    assert!(theirs.into_inner().records.is_empty());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_list_carries_bodies_where_asked_and_none_of_a_documents_policy(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "quiet", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    let page = "doc-page";
    service
        .create(None, page, permit(LEE_WATCHES_BOT))
        .await
        .unwrap();

    let request = service.request(pb::ListPoliciesRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(OWEN),
        org: ACME.to_owned(),
        bodies: false,
    });
    let bare = service.grpc.list_policies(request).await.unwrap();
    let bare = bare.into_inner().policies;
    assert!(bare.iter().all(|policy| {
        policy.body.is_none() && policy.updated_at.is_none() && policy.updated_by.is_empty()
    }));

    assert!(service.listed("quiet").await.body.is_some());
    let document = service.listed(page).await;
    assert_eq!(document.body, None);
    assert!(document.updated_at.is_some());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_name_past_the_bound_is_refused_and_an_older_long_one_is_cut(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(ADA), "quiet", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    let long = "가".repeat(101);
    sqlx::query("UPDATE policies SET name = $1")
        .bind(&long)
        .execute(&pool)
        .await
        .unwrap();

    let refused = service.rename(Some(ADA), "quiet", &long).await;
    assert_eq!(refused.unwrap_err().code(), Code::InvalidArgument);
    service.rename(Some(ADA), "quiet", "hush").await.unwrap();

    let written = service.writes_of("quiet").await;
    assert_eq!(written[0].name_from, "가".repeat(100));
    assert_eq!(written[0].name_to, "hush");
}
