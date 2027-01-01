//! What the service records of its own writes and denials, and who
//! reads it (ADR-0148), against the graph `main` runs.

use std::time::Duration;

use super::*;

impl Platform {
    pub(super) async fn audit(
        &mut self,
        reader: Option<Named>,
        org: &str,
    ) -> Result<Vec<pb::AuditRecord>, tonic::Status> {
        let request = self.request(pb::ListAuditRecordsRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: reader.and_then(subject),
            org: org.into(),
            page_size: 0,
            page_token: String::new(),
            policy: String::new(),
        });
        Ok(self
            .grpc
            .list_audit_records(request)
            .await?
            .into_inner()
            .records)
    }

    /// Whether the engine allows `who` the action on the bot.
    pub(super) async fn asks(&mut self, who: Named, action: &str, probe: bool) -> bool {
        self.asks_for(who, None, action, probe).await
    }

    /// Whether the engine allows `who`, with the bot `actor` acting for
    /// it where one is named, the action on the bot.
    pub(super) async fn asks_for(
        &mut self,
        who: Named,
        actor: Option<&str>,
        action: &str,
        probe: bool,
    ) -> bool {
        let request = self.request(EvaluateRequest {
            subject: subject(who),
            action: Some(Action {
                name: action.into(),
            }),
            resource: Some(Resource {
                r#type: BOT.0.into(),
                id: BOT.1.into(),
                properties: None,
            }),
            context: None,
            read: 0,
            probe,
            without_permits: false,
            actor: actor.map(|id| pb::Actor {
                r#type: "bot".into(),
                id: id.into(),
                iss: String::new(),
            }),
            asked_before: String::new(),
        });
        self.grpc
            .evaluate(request)
            .await
            .unwrap()
            .into_inner()
            .decision
    }
}

pub(super) fn of_kind(
    records: Vec<pb::AuditRecord>,
    kind: pb::AuditRecordKind,
) -> Vec<pb::AuditRecord> {
    records
        .into_iter()
        .filter(|r| r.kind == i32::from(kind))
        .collect()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_owner_and_an_administrator_read_the_audit_and_a_member_and_a_foreign_owner_cannot(
    pool: PgPool,
) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    service.audit(Some(OWEN), ACME).await.unwrap();
    service.audit(Some(ADA), ACME).await.unwrap();
    refused(service.audit(Some(LEE), ACME).await, Code::PermissionDenied);
    refused(service.audit(Some(GIL), ACME).await, Code::PermissionDenied);
    refused(service.audit(None, ACME).await, Code::PermissionDenied);
    // Control: the foreign owner reads its own organization's.
    service.audit(Some(GIL), GLOBEX).await.unwrap();

    let denials = of_kind(
        service.audit(Some(OWEN), ACME).await.unwrap(),
        pb::AuditRecordKind::Denial,
    );
    let reads: Vec<_> = denials
        .iter()
        .filter(|r| r.action == "iam:audit.read")
        .map(|r| r.subject.as_str())
        .collect();
    assert!(
        reads.contains(&LEE.1),
        "a denied read is recorded: {reads:?}"
    );
    assert!(reads.contains(&GIL.1), "{reads:?}");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_asked_for_a_bot_is_recorded_naming_the_bot_as_its_actor(pool: PgPool) {
    seed(&pool).await;
    // A bot acts for the subject only where it is the subject's: lee's
    // own bot carries lee as its owner, and one with none is its
    // organization's (ADR-0367 decision 3).
    let engine = Engine::load().unwrap();
    let owned = EntityChange::upsert(
        &engine,
        uid(LEE_BOT),
        1,
        Upsert {
            org: Some(uid(ORG)),
            owner: Some(uid(LEE)),
            parents: vec![uid(MEMBERS), uid(ORG)],
            ..Upsert::default()
        },
    )
    .unwrap();
    EntityStore::new(pool.clone(), engine)
        .apply(&[owned])
        .await
        .unwrap();
    let mut service = platform(pool).await;
    let actors = |records: Vec<pb::AuditRecord>| -> Vec<(String, String)> {
        of_kind(records, pb::AuditRecordKind::Denial)
            .into_iter()
            .filter(|r| r.action == "iam:bot.watch")
            .map(|r| (r.subject, r.actor))
            .collect()
    };

    // The bot holds no role that reads its own work, so its side
    // denies; the control below shows the owner's alone denies too, and
    // names no actor.
    assert!(
        !service
            .asks_for(LEE, Some(LEE_BOT.1), "iam:bot.watch", false)
            .await
    );
    assert!(!service.asks(KIM, "iam:bot.watch", false).await);

    let mut recorded = actors(service.audit(Some(OWEN), ACME).await.unwrap());
    recorded.sort();
    assert_eq!(
        recorded,
        [
            (KIM.1.to_owned(), String::new()),
            (LEE.1.to_owned(), LEE_BOT.1.to_owned()),
        ]
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_is_recorded_naming_its_policies_and_an_allow_or_a_probe_leaves_none(
    pool: PgPool,
) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let denials = |records| of_kind(records, pb::AuditRecordKind::Denial);

    assert!(service.asks(LEE, "iam:bot.read", false).await);
    assert!(
        denials(service.audit(Some(OWEN), ACME).await.unwrap())
            .iter()
            .all(|r| r.action != "iam:bot.read"),
        "an allow leaves no record"
    );

    service
        .create(Some(OWEN), "nobody", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "nobody").await.unwrap();
    assert!(!service.asks(LEE, "iam:bot.read", true).await);
    assert!(
        denials(service.audit(Some(OWEN), ACME).await.unwrap())
            .iter()
            .all(|r| r.action != "iam:bot.read"),
        "a probe is not recorded"
    );
    assert!(!service.asks(LEE, "iam:bot.read", false).await);
    assert!(!service.asks(LEE, "iam:bot.read", false).await);

    let recorded = denials(service.audit(Some(OWEN), ACME).await.unwrap());
    let [read] = recorded
        .iter()
        .filter(|r| r.action == "iam:bot.read")
        .collect::<Vec<_>>()
        .try_into()
        .unwrap();
    assert_eq!(read.subject, LEE.1);
    assert_eq!(read.resource, BOT.1);
    assert_eq!(read.service, "platform");
    assert_eq!(read.count, 2, "identical denials of an hour collapse");
    assert_eq!(read.policy_ids, [policy_of("nobody")]);
}

/// Stops a hung test and is not what it asserts: the batch is
/// answered in milliseconds, and an answer that waits for its record
/// does not come until the lock is released, which the test does
/// only after the answer.
///
/// It is 10 s, not longer, so that an answer made to wait 2 s for each
/// of twelve entries (24 s) still fails the test.
const HUNG_AFTER: Duration = Duration::from_secs(10);

/// The connections the batch's service holds open: the blocker, the
/// record worker and the evaluation, with one to spare.
const OWN_CONNECTIONS: u32 = 4;

/// Ends a run whose recorder never settles; not an assertion.
const SETTLES_BEFORE: Duration = Duration::from_secs(120);

/// A record's bound, far past [`HUNG_AFTER`]: the lock is released
/// once the batch is answered, so no record gives up before it.
const RECORD_BOUND: Duration = Duration::from_secs(300);

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_batch_of_denied_entries_is_answered_while_the_record_s_store_is_blocked(pool: PgPool) {
    seed(&pool).await;
    // The test's pool draws its connections from one budget every test of
    // the binary shares, and a connection the service opens inside the
    // answer's bound waits there for its turn: the bound is for the
    // answer and not for that queue. The service gets a pool of its own
    // on the same database, opened before the bound with every
    // connection the batch, the record worker and the blocker take.
    let own = PgPoolOptions::new()
        .min_connections(OWN_CONNECTIONS)
        .max_connections(OWN_CONNECTIONS)
        .connect_with(pool.connect_options().as_ref().clone())
        .await
        .unwrap();
    assert_eq!(
        own.num_idle(),
        OWN_CONNECTIONS as usize,
        "every connection the batch needs is open before its bound starts"
    );
    let recorder = Recorder::new(own.clone()).bounded(RECORD_BOUND);
    let mut service = recording_as(own.clone(), PLATFORM, recorder.clone()).await;
    let strangers: Vec<String> = (0..12)
        .map(|n| format!("grn:globex/iam/user/stranger-{n}"))
        .collect();
    let batch = pb::EvaluationsRequest {
        subject: None,
        action: Some(Action {
            name: "iam:bot.read".into(),
        }),
        resource: Some(Resource {
            r#type: BOT.0.into(),
            id: BOT.1.into(),
            properties: None,
        }),
        context: None,
        read: 0,
        evaluations: strangers
            .iter()
            .map(|id| pb::Evaluation {
                subject: Some(Subject {
                    r#type: "Iam::User".into(),
                    id: id.clone(),
                }),
                action: None,
                resource: None,
                context: None,
                probe: None,
                without_permits: None,
                actor: None,
            })
            .collect(),
        probe: false,
        without_permits: false,
        actor: None,
    };
    // The lock every new denial of the organization takes, held.
    let mut blocker = own.begin().await.unwrap();
    sqlx::query("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))")
        .bind(ACME)
        .execute(&mut *blocker)
        .await
        .unwrap();

    // The answer comes while the lock is still held, as the lock is
    // released only below.
    let request = service.request(batch);
    let answered = tokio::time::timeout(HUNG_AFTER, service.grpc.evaluations(request))
        .await
        .expect("the batch is answered while its records wait on the lock")
        .unwrap()
        .into_inner();

    assert_eq!(answered.evaluations.len(), strangers.len());
    assert!(answered.evaluations.iter().all(|e| !e.decision));
    // Control: the entries were denials a record was owed for, and
    // the lock was what held them back.
    blocker.rollback().await.unwrap();
    assert!(
        recorder.settled(SETTLES_BEFORE).await,
        "every queued denial is recorded once the lock is released"
    );
    let recorded = of_kind(
        service.audit(Some(OWEN), ACME).await.unwrap(),
        pb::AuditRecordKind::Denial,
    );
    let named = recorded
        .iter()
        .filter(|r| strangers.contains(&r.subject))
        .count();
    assert_eq!(named, strangers.len(), "each denial is recorded in the end");
    // The database is dropped when the test ends, which waits on any
    // connection still open to it.
    own.close().await;
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_write_leaves_a_record_naming_who_wrote_it(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    service
        .create(Some(OWEN), "watch", permit(LEE_WATCHES_BOT))
        .await
        .unwrap();

    let writes = of_kind(
        service.audit(Some(ADA), ACME).await.unwrap(),
        pb::AuditRecordKind::Write,
    );
    let made = &writes[0];
    assert_eq!(made.resource, policy_of("watch"));
    assert_eq!(made.outcome, "created");
    assert_eq!(made.subject, OWEN.1);
    assert_eq!(made.service, "platform");
    assert_eq!(made.version_to, 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_failing_record_changes_no_answer_and_stops_a_write(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(OWEN), "nobody", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "nobody").await.unwrap();
    let before = (
        service.asks(LEE, "iam:bot.read", false).await,
        service.asks(LEE, "iam:bot.watch", false).await,
    );

    sqlx::query("ALTER TABLE audit_records ADD CONSTRAINT refuse CHECK (false) NOT VALID")
        .execute(&pool)
        .await
        .unwrap();

    let after = (
        service.asks(LEE, "iam:bot.read", false).await,
        service.asks(LEE, "iam:bot.watch", false).await,
    );
    assert_eq!(before, after, "a denial is answered as without a record");
    assert_eq!(after, (false, false));
    refused(
        service
            .create(Some(OWEN), "watch", permit(LEE_WATCHES_BOT))
            .await,
        Code::Unavailable,
    );
    assert!(
        service
            .list(Some(OWEN), ACME)
            .await
            .unwrap()
            .iter()
            .all(|p| p.policy != policy_of("watch")),
        "a write that cannot be recorded is not made"
    );
}

/// `User` declares no `nickname`, so this `forbid` errors when read.
const ERRORING_FORBID: &str = r#"forbid (
    principal is Iam::User,
    action == Iam::Action::"bot.read",
    resource
) when { principal.nickname == "x" };"#;

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_decision_that_fails_closed_is_recorded_as_a_fault_and_not_as_its_error(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(OWEN), "broken", guardrail(NO_ONE_READS_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "broken").await.unwrap();
    sqlx::query(
        "INSERT INTO policy_versions (policy_grn, version, body, created_by)
         VALUES ($1, 2, jsonb_build_object('kind', 'guardrail', 'source', $2::text), 'test')",
    )
    .bind(policy_of("broken"))
    .bind(ERRORING_FORBID)
    .execute(&pool)
    .await
    .unwrap();
    sqlx::query("UPDATE policies SET default_version = 2 WHERE grn = $1")
        .bind(policy_of("broken"))
        .execute(&pool)
        .await
        .unwrap();

    assert!(!service.asks(LEE, "iam:bot.read", false).await);

    let recorded = of_kind(
        service.audit(Some(OWEN), ACME).await.unwrap(),
        pb::AuditRecordKind::Denial,
    );
    let [read] = recorded
        .iter()
        .filter(|r| r.action == "iam:bot.read")
        .collect::<Vec<_>>()
        .try_into()
        .unwrap();
    assert_eq!(read.policy_ids, ["fault"], "nothing of the error's text");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_refused_for_a_role_the_writer_lacks_is_recorded_as_a_denial(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;

    service
        .create(Some(ADA), "kim-member", role_link(Role::Member, KIM))
        .await
        .unwrap();
    refused(
        service
            .create(Some(ADA), "kim-owner", role_link(Role::Owner, KIM))
            .await,
        Code::PermissionDenied,
    );

    let records = service.audit(Some(OWEN), ACME).await.unwrap();
    let [denial] = of_kind(records.clone(), pb::AuditRecordKind::Denial)
        .iter()
        .filter(|r| r.action == "iam:policy.link")
        .cloned()
        .collect::<Vec<_>>()
        .try_into()
        .unwrap();
    assert_eq!(denial.subject, ADA.1);
    assert_eq!(denial.resource, ACME);
    assert_eq!(denial.service, "platform");
    assert!(denial.policy_ids.is_empty());
    let writes = of_kind(records, pb::AuditRecordKind::Write);
    let resources: Vec<_> = writes.iter().map(|w| w.resource.as_str()).collect();
    assert!(resources.contains(&policy_of("kim-member").as_str()));
    assert!(
        !resources.contains(&policy_of("kim-owner").as_str()),
        "the refused write is a denial and not a write"
    );
}
