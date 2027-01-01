//! What the platform is answered for the file of a company's data
//! (ADR-0479 decision 4): all of it, whatever the organization's own
//! rules say, and nobody else.

use super::*;

/// The owner may read neither a policy nor a record.
const OWNER_READS_NOTHING: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/owen",
    action in [Iam::Action::"policy.read", Iam::Action::"audit.read"],
    resource == Iam::Org::"grn:root/iam/org/acme"
);"#;

impl Platform {
    async fn export_policies(
        &mut self,
        org: &str,
        limit: i32,
    ) -> Result<Vec<pb::ExportedVersion>, tonic::Status> {
        let mut all: Vec<pb::ExportedVersion> = Vec::new();
        loop {
            let (after_policy, after_version) = all.last().map_or_else(Default::default, |last| {
                (
                    last.policy.as_ref().unwrap().policy.clone(),
                    last.version.as_ref().unwrap().version,
                )
            });
            let request = self.request(pb::ExportPoliciesRequest {
                org: org.into(),
                after_policy,
                after_version,
                limit,
            });
            let page = self.grpc.export_policies(request).await?.into_inner();
            let held = page.versions.len();
            all.extend(page.versions);
            if held < usize::try_from(limit).unwrap() {
                return Ok(all);
            }
        }
    }

    async fn export_records(
        &mut self,
        org: &str,
        limit: i32,
    ) -> Result<Vec<pb::AuditRecord>, tonic::Status> {
        let mut all: Vec<pb::AuditRecord> = Vec::new();
        loop {
            let request = self.request(pb::ExportAuditRecordsRequest {
                org: org.into(),
                after: all.last().map_or(0, |last| last.id),
                limit,
            });
            let page = self.grpc.export_audit_records(request).await?.into_inner();
            let held = page.records.len();
            all.extend(page.records);
            if held < usize::try_from(limit).unwrap() {
                return Ok(all);
            }
        }
    }
}

/// The policy's own name and the version's number.
fn named(versions: &[pb::ExportedVersion]) -> Vec<(&str, i32)> {
    versions
        .iter()
        .map(|held| {
            let policy = &held.policy.as_ref().unwrap().policy;
            (
                policy.rsplit('/').next().unwrap(),
                held.version.as_ref().unwrap().version,
            )
        })
        .collect()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_export_has_every_version_of_every_policy_whatever_the_owner_may_read(pool: PgPool) {
    seed(&pool).await;
    let stored = pool.clone();
    let mut service = platform(pool).await;
    let owner = Some(OWEN);
    service
        .create(owner, "draft", permit(LEE_WATCHES_BOT))
        .await
        .unwrap();
    service
        .create(owner, "guard", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    service
        .append(owner, "guard", guardrail(OWNER_READS_NOTHING))
        .await
        .unwrap();
    service.activate(owner, "guard").await.unwrap();
    service.roll_back(owner, "guard", 2).await.unwrap();
    // Control: the rule holds, so the read for a reader is refused.
    refused(service.list(owner, ACME).await, Code::PermissionDenied);

    let whole = service.export_policies(ACME, 100).await.unwrap();

    assert_eq!(
        named(&whole),
        [
            ("ada", 1),
            ("draft", 1),
            ("guard", 1),
            ("guard", 2),
            ("kim", 1),
            ("lee", 1),
            ("owen", 1),
        ]
    );
    let bodies: Vec<_> = whole[1..4]
        .iter()
        .map(|held| held.version.as_ref().unwrap().body.clone().unwrap())
        .collect();
    assert_eq!(
        bodies,
        [
            permit(LEE_WATCHES_BOT),
            guardrail(NO_ONE_WATCHES_BOT),
            guardrail(OWNER_READS_NOTHING),
        ]
    );
    let statuses: Vec<_> = whole[1..3]
        .iter()
        .map(|held| {
            let policy = held.policy.as_ref().unwrap();
            (policy.status(), policy.kind(), policy.default_version)
        })
        .collect();
    assert_eq!(
        statuses,
        [
            (pb::PolicyStatus::Draft, pb::PolicyKind::Permit, 1),
            (pb::PolicyStatus::Active, pb::PolicyKind::Guardrail, 2),
        ]
    );
    for held in &whole {
        let version = held.version.as_ref().unwrap();
        assert!(!version.created_by.is_empty(), "{held:?}");
        assert!(version.created_at.is_some(), "{held:?}");
        assert!(held.policy_created_at.is_some(), "{held:?}");
        assert!(held.policy.as_ref().unwrap().updated_at.is_some());
    }

    // A page may end within a policy, and the next goes on there.
    assert_eq!(service.export_policies(ACME, 1).await.unwrap(), whole);
    assert_eq!(service.export_policies(ACME, 3).await.unwrap(), whole);

    // Each version says how its text is read: one stored before the
    // actions were divided, and every other stored since.
    // A stored version never changes, so the test lifts that to make one
    // as an earlier release left it.
    for statement in [
        "ALTER TABLE policy_versions DISABLE TRIGGER USER",
        "UPDATE policy_versions SET divided = false
         WHERE version = 1 AND policy_grn LIKE '%/guard'",
    ] {
        sqlx::query(statement).execute(&stored).await.unwrap();
    }
    let read: Vec<_> = service
        .export_policies(ACME, 100)
        .await
        .unwrap()
        .iter()
        .map(|held| held.divided_actions)
        .collect();
    assert_eq!(read, [true, true, false, true, true, true, true]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_export_has_every_write_and_denial_kept_and_no_trial(pool: PgPool) {
    seed(&pool).await;
    sqlx::query(
        "INSERT INTO audit_records (org_grn, kind, bucket, count, last_at)
         VALUES ($1, 'denial-overflow', 20600, 7, now()),
                ($2, 'denial-overflow', 20600, 9, now())",
    )
    .bind(ACME)
    .bind(GLOBEX)
    .execute(&pool)
    .await
    .unwrap();
    sqlx::query(
        "INSERT INTO audit_records
             (org_grn, kind, service, subject, actor, askers, action, resource, outcome,
              policy_ids, identity, bucket, count)
         VALUES ($1, 'denial', 'platform', $2, $3, ARRAY[$4], 'iam:bot.watch', $3, 'deny',
                 ARRAY['floor'], 'x', 1, 3)",
    )
    .bind(ACME)
    .bind(ACME)
    .bind(BOT.1)
    .bind(LEE.1)
    .execute(&pool)
    .await
    .unwrap();
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(OWEN), "guard", guardrail(OWNER_READS_NOTHING))
        .await
        .unwrap();
    service.activate(Some(OWEN), "guard").await.unwrap();
    sqlx::query(
        "INSERT INTO audit_trials
             (org_grn, service, asker, subject, action, resource, decided_now, decided_applied,
              identity, bucket)
         SELECT $1, 'platform', $2, $2, 'iam:bot.watch', $3, 'allow', 'deny', 'x', 1",
    )
    .bind(ACME)
    .bind(OWEN.1)
    .bind(BOT.1)
    .execute(&pool)
    .await
    .unwrap();

    // Past its retention, and stored after the sweep of the start.
    sqlx::query(
        "INSERT INTO audit_records (org_grn, kind, bucket, count, last_at)
         VALUES ($1, 'denial-overflow', 20000, 8, now() - interval '91 days')",
    )
    .bind(ACME)
    .execute(&pool)
    .await
    .unwrap();

    let whole = service.export_records(ACME, 100).await.unwrap();

    // The seed's own writes come first.
    let shown: Vec<_> = whole
        .iter()
        .filter(|record| {
            !record.resource.contains("/policy/") || record.resource.ends_with("guard")
        })
        .map(|record| (record.kind(), record.outcome.as_str(), record.count))
        .collect();
    assert_eq!(
        shown,
        [
            (pb::AuditRecordKind::DenialOverflow, "", 7),
            (pb::AuditRecordKind::Denial, "deny", 3),
            (pb::AuditRecordKind::Write, "created", 1),
            (pb::AuditRecordKind::Write, "activated", 1),
        ]
    );
    let seeded: i64 = sqlx::query_scalar(
        "SELECT count(*) FROM audit_records WHERE org_grn = $1 AND kind = 'write'",
    )
    .bind(ACME)
    .fetch_one(&pool)
    .await
    .unwrap();
    assert_eq!(i64::try_from(whole.len()).unwrap(), seeded + 2);
    let denial = whole
        .iter()
        .find(|record| record.kind() == pb::AuditRecordKind::Denial)
        .unwrap();
    assert_eq!(denial.subject, ACME);
    assert_eq!(denial.actor, BOT.1);
    assert_eq!(denial.askers, [LEE.1]);
    assert_eq!(denial.policy_ids, ["floor"]);
    assert_eq!(whole.iter().filter(|r| r.day.is_some()).count(), 1);

    assert_eq!(service.export_records(ACME, 1).await.unwrap(), whole);
    assert_eq!(service.export_records(ACME, 2).await.unwrap(), whole);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_export_is_answered_to_the_platform_alone_and_a_page_has_a_limit(pool: PgPool) {
    seed(&pool).await;
    // An installation that the service serves is out of scope, and a
    // token of a person or a bot is of no caller at all.
    for (sub, code) in [
        (CODEHUB, Code::PermissionDenied),
        (OWEN.1, Code::PermissionDenied),
        (BOT.1, Code::PermissionDenied),
    ] {
        let mut other = as_caller(pool.clone(), sub).await;
        refused(other.export_policies(ACME, 100).await, code);
        refused(other.export_records(ACME, 100).await, code);
    }
    let mut service = platform(pool).await;
    for limit in [0, -1, 101] {
        let request = service.request(pb::ExportPoliciesRequest {
            org: ACME.into(),
            limit,
            ..pb::ExportPoliciesRequest::default()
        });
        refused(
            service.grpc.export_policies(request).await,
            Code::InvalidArgument,
        );
        let request = service.request(pb::ExportAuditRecordsRequest {
            org: ACME.into(),
            limit,
            ..pb::ExportAuditRecordsRequest::default()
        });
        refused(
            service.grpc.export_audit_records(request).await,
            Code::InvalidArgument,
        );
    }
    refused(
        service.export_policies("acme", 100).await,
        Code::InvalidArgument,
    );
    refused(
        service.export_records("acme", 100).await,
        Code::InvalidArgument,
    );
}
