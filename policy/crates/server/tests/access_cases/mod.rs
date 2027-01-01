//! What the service answers of the access log: what it leaves out, how
//! its pages follow and what it refuses.

use std::time::Duration;

use super::*;

/// Every write and denial, newest first, `limit` at a time.
fn asking() -> pb::ListAccessRequest {
    pb::ListAccessRequest {
        writer: subject(ADA),
        org: ACME.into(),
        writes: true,
        denials: true,
        limit: 101,
        ..pb::ListAccessRequest::default()
    }
}

async fn read(
    service: &mut Platform,
    asked: pb::ListAccessRequest,
) -> Result<pb::ListAccessResponse, tonic::Status> {
    let request = service.request(asked);
    Ok(service.grpc.list_access(request).await?.into_inner())
}

fn of<'a>(lines: &'a [pb::AuditRecord], resource: &str) -> Vec<&'a pb::AuditRecord> {
    lines
        .iter()
        .filter(|line| line.resource == resource)
        .collect()
}

/// A write of `resource` by `writer`, or by the bot `actor` for it.
async fn written(
    pool: &PgPool,
    writer: &str,
    actor: Option<&str>,
    askers: &[&str],
    resource: &str,
) {
    sqlx::query(
        "INSERT INTO audit_records
             (org_grn, kind, service, subject, actor, askers, action, resource, outcome)
         VALUES ($1, 'write', 'platform', $2, $3, $4, 'iam:policy.create', $5, 'created')",
    )
    .bind(ACME)
    .bind(writer)
    .bind(actor)
    .bind(askers.iter().map(|&a| a.to_owned()).collect::<Vec<_>>())
    .bind(resource)
    .execute(pool)
    .await
    .unwrap();
}

async fn create_part_of(
    service: &mut Platform,
    slug: &str,
    part_of_change: &str,
) -> Result<(), tonic::Status> {
    let request = service.request(pb::CreatePolicyRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(ADA),
        org: ACME.into(),
        policy: policy_of(slug),
        name: slug.into(),
        body: Some(guardrail(NO_ONE_WATCHES_BOT)),
        part_of_change: part_of_change.into(),
        needs_carried: 0,
    });
    service.grpc.create_policy(request).await.map(|_| ())
}

/// A write that is part of a change is stored with the change's number
/// and left out of the access log, whether it creates, activates or
/// deletes.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_part_of_a_change_is_no_line_of_the_access_log(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;

    create_part_of(&mut service, "marked", "7").await.unwrap();
    let request = service.request(pb::ActivatePolicyRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(ADA),
        org: ACME.into(),
        policy: policy_of("marked"),
        part_of_change: "8".into(),
        needs_carried: 0,
    });
    service.grpc.activate_policy(request).await.unwrap();
    let request = service.request(pb::DeletePolicyRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(ADA),
        org: ACME.into(),
        policy: policy_of("marked"),
        part_of_change: "9".into(),
        needs_carried: 0,
    });
    service.grpc.delete_policy(request).await.unwrap();
    create_part_of(&mut service, "plain", "").await.unwrap();

    let lines = read(&mut service, asking()).await.unwrap().records;
    assert!(of(&lines, &policy_of("marked")).is_empty(), "{lines:?}");
    assert_eq!(of(&lines, &policy_of("plain")).len(), 1, "{lines:?}");

    let request = service.request(pb::ListAuditRecordsRequest {
        actor: service.bot(),
        askers: service.askers(),
        writer: subject(ADA),
        org: ACME.into(),
        ..pb::ListAuditRecordsRequest::default()
    });
    let records = service.grpc.list_audit_records(request).await.unwrap();
    let records = records.into_inner().records;
    let numbers = |resource: &str| {
        of(&records, resource)
            .iter()
            .map(|record| record.part_of_change.as_str())
            .collect::<Vec<_>>()
    };
    assert_eq!(numbers(&policy_of("marked")), ["9", "8", "7"]);
    assert_eq!(numbers(&policy_of("plain")), [""]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_is_named_by_a_positive_number_alone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    for stated in ["0", "-1", "+1", "07", " 1", "one", "9223372036854775808"] {
        refused(
            create_part_of(&mut service, "guard", stated).await,
            Code::InvalidArgument,
        );
    }
    create_part_of(&mut service, "guard", "9223372036854775807")
        .await
        .unwrap();
}

/// A purge takes a rule whoever wrote it, so its removal is marked
/// only where the platform wrote the rule.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_purge_marks_the_removal_of_what_the_platform_wrote_alone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(None, LEE_ADMIN, role_link(Role::Admin, LEE))
        .await
        .unwrap();
    service
        .create(
            Some(ADA),
            "by-ada",
            guardrail(
                r#"forbid (principal == Iam::User::"grn:acme/iam/user/lee", action, resource);"#,
            ),
        )
        .await
        .unwrap();

    let request = service.request(pb::PurgePoliciesRequest {
        bot: service.bot(),
        askers: service.askers(),
        actor: subject(ADA),
        org: ACME.into(),
        entities: entity(LEE).into_iter().collect(),
        id_prefix: String::new(),
        part_of_change: "7".into(),
        keeps_naming: false,
        needs_carried: 0,
    });
    service.grpc.purge_policies(request).await.unwrap();

    let lines = read(&mut service, asking()).await.unwrap().records;
    let outcomes = |resource: String| {
        of(&lines, &resource)
            .iter()
            .map(|line| line.outcome.clone())
            .collect::<Vec<_>>()
    };
    assert_eq!(outcomes(policy_of("by-ada")), ["removed", "created"]);
    // Its writes named no writer and its identifier is reserved, so
    // neither its creation nor its marked removal is a line.
    assert!(outcomes(policy_of(LEE_ADMIN)).is_empty(), "{lines:?}");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn pages_of_the_access_log_follow_one_another(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    for slug in ["a", "b"] {
        create_part_of(&mut service, slug, "").await.unwrap();
    }

    let first = pb::ListAccessRequest {
        limit: 1,
        ..asking()
    };
    let page = read(&mut service, first.clone()).await.unwrap();
    assert_eq!(page.records[0].resource, policy_of("b"));
    let next = pb::ListAccessRequest {
        before: Some(pb::AccessPosition {
            at: page.records[0].first_at,
            id: page.records[0].id,
        }),
        ..first
    };
    let page = read(&mut service, next).await.unwrap();
    assert_eq!(page.records[0].resource, policy_of("a"));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_kind_of_who_and_who_asked_are_read_through_the_service(pool: PgPool) {
    seed(&pool).await;
    let person = "grn:root/iam/user/sam";
    written(&pool, person, None, &[], "grn:acme/iam/policy/by-person").await;
    written(
        &pool,
        ACME,
        Some(ADA_BOT.1),
        &[person],
        "grn:acme/iam/policy/by-bot",
    )
    .await;
    let mut service = platform(pool).await;

    let mut resources = async |who_kind: pb::AccessWhoKind| {
        let asked = pb::ListAccessRequest {
            who: vec![person.into()],
            who_kind: who_kind.into(),
            ..asking()
        };
        read(&mut service, asked).await.unwrap().records
    };
    let people = resources(pb::AccessWhoKind::Person).await;
    assert_eq!(people.len(), 1);
    assert_eq!(people[0].resource, "grn:acme/iam/policy/by-person");
    let bots = resources(pb::AccessWhoKind::Bot).await;
    assert_eq!(bots.len(), 1);
    assert_eq!(bots[0].resource, "grn:acme/iam/policy/by-bot");
    assert_eq!(bots[0].askers, [person]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_refused_read_of_the_access_log_is_a_line_of_it(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    let asked = pb::ListAccessRequest {
        writer: subject(KIM),
        ..asking()
    };
    refused(read(&mut service, asked).await, Code::PermissionDenied);

    let lines = read(&mut service, asking()).await.unwrap().records;
    let denied = of(&lines, ACME);
    assert_eq!(denied.len(), 1, "{lines:?}");
    assert_eq!(
        (denied[0].subject.as_str(), denied[0].action.as_str()),
        (KIM.1, "iam:audit.read")
    );
}

/// A scoped caller is refused at the first door, before anything is
/// asked of the store.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_access_log_is_the_platforms_to_read(pool: PgPool) {
    seed(&pool).await;
    let mut service = as_caller(pool, CODEHUB).await;

    let status = read(&mut service, asking()).await.unwrap_err();
    assert_eq!(
        (status.code(), status.message()),
        (
            Code::PermissionDenied,
            "an audit read is outside what this caller may reach"
        )
    );
}

/// A page read while a denial still waits for its record does not pass
/// for a whole one.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_page_that_did_not_wait_out_the_denials_says_it_is_incomplete(pool: PgPool) {
    seed(&pool).await;
    let recorder = Recorder::new(pool.clone()).bounded(Duration::from_secs(60));
    let mut service = recording_as(pool.clone(), PLATFORM, recorder).await;
    assert!(
        !read(&mut service, asking())
            .await
            .unwrap()
            .denials_incomplete
    );

    // No record is written while this is held, and every read goes on.
    let mut held = pool.begin().await.unwrap();
    sqlx::query("LOCK TABLE audit_records IN EXCLUSIVE MODE")
        .execute(&mut *held)
        .await
        .unwrap();
    let asked = pb::ListAccessRequest {
        writer: subject(KIM),
        ..asking()
    };
    refused(read(&mut service, asked).await, Code::PermissionDenied);

    let page = read(&mut service, asking()).await.unwrap();
    assert!(page.denials_incomplete);
    let writes_alone = pb::ListAccessRequest {
        denials: false,
        ..asking()
    };
    let page = read(&mut service, writes_alone).await.unwrap();
    assert!(!page.denials_incomplete);
    held.rollback().await.unwrap();
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_access_read_past_a_bound_is_refused_as_malformed(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let at = |seconds, nanos| Some(prost_types::Timestamp { seconds, nanos });
    let many = |count: usize| vec![KIM.1.to_owned(); count];
    let found = |grns, name| Some(pb::AccessSearch { grns, name });

    let within = pb::ListAccessRequest {
        who: many(20),
        search: found(many(50), "n".repeat(100)),
        actions: vec!["iam:audit.read".into(); 500],
        from: at(-62_135_596_800, 0),
        to: at(253_402_300_799, 999_999_999),
        before: Some(pb::AccessPosition {
            at: at(0, 0),
            id: 1,
        }),
        ..asking()
    };
    read(&mut service, within).await.unwrap();

    let past = [
        pb::ListAccessRequest {
            who: many(21),
            ..asking()
        },
        pb::ListAccessRequest {
            search: found(many(51), String::new()),
            ..asking()
        },
        pb::ListAccessRequest {
            search: found(Vec::new(), "n".repeat(101)),
            ..asking()
        },
        pb::ListAccessRequest {
            actions: vec!["iam:audit.read".into(); 501],
            ..asking()
        },
        pb::ListAccessRequest {
            who: vec!["g".repeat(513)],
            ..asking()
        },
        pb::ListAccessRequest {
            from: at(-62_135_596_801, 0),
            ..asking()
        },
        pb::ListAccessRequest {
            to: at(253_402_300_800, 0),
            ..asking()
        },
        pb::ListAccessRequest {
            to: at(0, -1),
            ..asking()
        },
        pb::ListAccessRequest {
            before: Some(pb::AccessPosition {
                at: at(i64::MAX, 0),
                id: 1,
            }),
            ..asking()
        },
        pb::ListAccessRequest {
            before: Some(pb::AccessPosition {
                at: at(0, 0),
                id: 0,
            }),
            ..asking()
        },
    ];
    for asked in past {
        refused(read(&mut service, asked).await, Code::InvalidArgument);
    }
}
