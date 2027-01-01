//! `CheckPolicy` over the graph `main` runs: who may ask it, what it
//! answers, and that it leaves nothing behind (ADR-0427).

use sqlx::PgPool;
use tonic::{Code, Status};

use super::*;

impl Platform {
    pub(super) async fn check(
        &mut self,
        writer: Named,
        org: &str,
        kind: pb::PolicyKind,
        draft: pb::check_policy_request::Draft,
    ) -> Result<pb::CheckPolicyResponse, Status> {
        let request = self.request(pb::CheckPolicyRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(writer),
            org: org.to_owned(),
            kind: kind.into(),
            draft: Some(draft),
        });
        Ok(self.grpc.check_policy(request).await?.into_inner())
    }
}

pub(super) fn text(source: &str) -> pb::check_policy_request::Draft {
    pb::check_policy_request::Draft::Text(source.to_owned())
}

async fn rows(pool: &PgPool, table: &str) -> i64 {
    sqlx::query_scalar(sqlx::AssertSqlSafe(format!("SELECT count(*) FROM {table}")))
        .fetch_one(pool)
        .await
        .unwrap()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_check_asks_the_right_the_kinds_write_asks_and_leaves_nothing_behind(pool: PgPool) {
    use pb::PolicyKind::{Guardrail, Permit, RoleLink};
    seed(&pool).await;
    let recorder = Recorder::new(pool.clone());
    let mut service = recording_as(pool.clone(), PLATFORM, recorder.clone()).await;
    let policies = rows(&pool, "policies").await;
    let records = rows(&pool, "audit_records").await;

    for (writer, kind, source, allowed) in [
        (OWEN, Permit, LEE_WATCHES_BOT, true),
        (ADA, Permit, LEE_WATCHES_BOT, false),
        (ADA, Guardrail, NO_ONE_WATCHES_BOT, true),
        (LEE, Guardrail, NO_ONE_WATCHES_BOT, false),
        (GIL, Permit, LEE_WATCHES_BOT, false),
        (GIL, Guardrail, NO_ONE_WATCHES_BOT, false),
    ] {
        let answered = service.check(writer, ACME, kind, text(source)).await;
        if allowed {
            let answered = answered.unwrap();
            assert_eq!(answered.problems, Vec::new(), "{writer:?}");
            assert!(answered.choices.is_some(), "{writer:?}");
        } else {
            refused(answered, Code::PermissionDenied);
        }
    }
    refused(
        service
            .check(OWEN, ACME, RoleLink, text(LEE_WATCHES_BOT))
            .await,
        Code::InvalidArgument,
    );
    refused(
        as_caller(pool.clone(), CODEHUB)
            .await
            .check(OWEN, ACME, Permit, text(LEE_WATCHES_BOT))
            .await,
        Code::PermissionDenied,
    );

    assert!(recorder.settled(std::time::Duration::from_secs(5)).await);
    assert_eq!(rows(&pool, "policies").await, policies);
    assert_eq!(rows(&pool, "audit_records").await, records);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn choices_are_written_as_the_text_a_write_takes_and_reads(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let choices = pb::PolicyChoices {
        who: [LEE, KIM]
            .into_iter()
            .map(|who| pb::PolicyTarget {
                target: Some(pb::policy_target::Target::Entity(entity(who).unwrap())),
            })
            .collect(),
        actions: vec!["iam:bot.watch".to_owned()],
        r#where: vec![pb::PolicyTarget {
            target: Some(pb::policy_target::Target::Entity(entity(BOT).unwrap())),
        }],
        when: Vec::new(),
    };

    let written = service
        .check(
            OWEN,
            ACME,
            pb::PolicyKind::Permit,
            pb::check_policy_request::Draft::Choices(choices.clone()),
        )
        .await
        .unwrap();
    assert_eq!(written.problems, Vec::new());
    assert_eq!(written.choices, Some(choices.clone()));
    service
        .create(Some(OWEN), "watch", permit(&written.text))
        .await
        .unwrap();
    service.activate(Some(OWEN), "watch").await.unwrap();
    assert!(service.watches(LEE).await);
    assert!(service.watches(KIM).await);

    let read = service
        .check(OWEN, ACME, pb::PolicyKind::Permit, text(&written.text))
        .await
        .unwrap();
    assert_eq!(read.choices, Some(choices));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_problem_is_the_writes_refusal_at_its_place(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let broken = "forbid (principal,\n  action,\n  resource) when { context. };";

    let answered = service
        .check(ADA, ACME, pb::PolicyKind::Guardrail, text(broken))
        .await
        .unwrap();
    let written = service
        .create(Some(ADA), "broken", guardrail(broken))
        .await
        .unwrap_err();
    assert_eq!(answered.problems.len(), 1);
    assert_eq!(answered.problems[0].message, written.message());
    assert_eq!(answered.problems[0].line, 3);
    assert!(answered.problems[0].column > 0);
    assert_eq!((answered.choices, answered.text.as_str()), (None, ""));
}
