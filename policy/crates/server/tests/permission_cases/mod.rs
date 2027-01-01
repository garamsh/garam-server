//! `TestPermissions` over the graph `main` runs: what it answers for
//! several actions, whom it names a policy to, and what it leaves
//! behind (ADR-0456).

use std::collections::HashMap;

use sqlx::PgPool;
use tonic::{Code, Status};

use super::*;

const TOOL: &str = "iam:bot.tool-call";
/// The asker still reads the bot, as a test of it asks.
const LEE_NOT_READS_BOT: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/lee",
    action == Iam::Action::"bot.read",
    resource == Iam::Bot::"grn:acme/iam/bot/bot"
);"#;

pub(super) struct Asking {
    subject: Named,
    resource: Named,
    actions: Vec<&'static str>,
    context: Vec<(&'static str, &'static str)>,
    draft: Option<pb::PermissionDraft>,
}

pub(super) fn of(subject: Named, resource: Named, actions: &[&'static str]) -> Asking {
    Asking {
        subject,
        resource,
        actions: actions.to_vec(),
        context: Vec::new(),
        draft: None,
    }
}

fn drafting(kind: pb::PolicyKind, text: &str) -> Option<pb::PermissionDraft> {
    Some(pb::PermissionDraft {
        kind: kind.into(),
        text: text.to_owned(),
        policy: String::new(),
    })
}

impl Platform {
    pub(super) async fn test(
        &mut self,
        writer: Named,
        asking: Asking,
    ) -> Result<pb::TestPermissionsResponse, Status> {
        let request = self.request(pb::TestPermissionsRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(writer),
            org: ACME.to_owned(),
            subject: subject(asking.subject),
            resource: Some(Resource {
                r#type: asking.resource.0.to_owned(),
                id: asking.resource.1.to_owned(),
                properties: None,
            }),
            actions: asking
                .actions
                .into_iter()
                .map(|name| Action {
                    name: name.to_owned(),
                })
                .collect(),
            context: asking
                .context
                .into_iter()
                .map(|(key, value)| (key.to_owned(), value.to_owned()))
                .collect::<HashMap<_, _>>(),
            draft: asking.draft,
        });
        Ok(self.grpc.test_permissions(request).await?.into_inner())
    }
}

/// The names of the policies an answer says it rests on.
fn named(answer: &pb::PermissionAnswer) -> Vec<&str> {
    answer
        .deciding
        .as_ref()
        .expect("the writer may read policies")
        .policies
        .iter()
        .map(|policy| policy.name.as_str())
        .collect()
}

async fn trials(pool: &PgPool) -> i64 {
    sqlx::query_scalar("SELECT count(*) FROM audit_trials")
        .fetch_one(pool)
        .await
        .unwrap()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn stored_policies_answer_each_action_name_what_they_rest_on_and_are_recorded(pool: PgPool) {
    use pb::TrialDecision::{Allow, Deny, Unspecified};
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(OWEN), "quiet", guardrail(LEE_NOT_READS_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "quiet").await.unwrap();

    let asked = of(LEE, BOT, &["iam:bot.read", "iam:bot.watch"]);
    let answer = service.test(OWEN, asked).await.unwrap();

    let [read, watch] = answer.answers.as_slice() else {
        panic!("one answer an action: {answer:?}");
    };
    assert_eq!((read.action.as_str(), read.now()), ("iam:bot.read", Deny));
    assert_eq!(read.applied(), Unspecified, "there is no draft");
    assert_eq!(named(read), vec!["quiet"]);
    assert_eq!(watch.now(), Deny);
    assert!(named(watch).is_empty(), "no policy made this denial");
    assert_eq!(trials(&pool).await, 2);

    let answer = service
        .test(OWEN, of(LEE, ORG, &["iam:org.read"]))
        .await
        .unwrap();
    assert_eq!(answer.answers[0].now(), Allow);
    assert_eq!(named(&answer.answers[0]), vec!["seeded"]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_writer_without_the_read_right_is_told_no_policy(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    let blind = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"policy.read",
    resource
);"#;
    service
        .create(Some(OWEN), "blind", guardrail(blind))
        .await
        .unwrap();
    service.activate(Some(OWEN), "blind").await.unwrap();

    let answer = service
        .test(ADA, of(LEE, ORG, &["iam:org.read"]))
        .await
        .unwrap();

    assert_eq!(answer.answers[0].now(), pb::TrialDecision::Allow);
    assert_eq!(answer.answers[0].deciding, None);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_draft_is_decided_in_force_beside_today_and_stores_nothing(pool: PgPool) {
    use pb::TrialDecision::{Allow, Deny};
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let policies = service.list(Some(OWEN), ACME).await.unwrap().len();
    let asked = Asking {
        draft: drafting(pb::PolicyKind::Permit, LEE_WATCHES_BOT),
        ..of(LEE, BOT, &["iam:bot.watch"])
    };

    let answer = service.test(OWEN, asked).await.unwrap();

    let watch = &answer.answers[0];
    assert_eq!((watch.now(), watch.applied()), (Deny, Allow));
    assert!(!service.watches(LEE).await);
    assert_eq!(
        service.list(Some(OWEN), ACME).await.unwrap().len(),
        policies
    );

    let broken = Asking {
        draft: drafting(pb::PolicyKind::Guardrail, "forbid ("),
        ..of(LEE, BOT, &["iam:bot.watch"])
    };
    let answer = service.test(OWEN, broken).await.unwrap();
    assert_eq!((answer.problems.len(), answer.answers.len()), (1, 0));
    assert_eq!(trials(&pool).await, 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_test_is_held_to_what_a_trial_is_held_to(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let asked = || of(LEE, BOT, &["iam:bot.read"]);

    let mut messages = Vec::new();
    for asking in [
        of(
            LEE,
            ("Iam::Bot", "grn:acme/iam/bot/none"),
            &["iam:bot.read"],
        ),
        of(LEE, GLOBEX_ORG, &["iam:org.read"]),
        of(GIL, ORG, &["iam:org.read"]),
    ] {
        let status = service.test(OWEN, asking).await.unwrap_err();
        assert_eq!(status.code(), Code::NotFound, "{status}");
        messages.push(status.message().to_owned());
    }
    messages.dedup();
    assert_eq!(messages.len(), 1, "one refusal: {messages:?}");

    refused(service.test(LEE, asked()).await, Code::PermissionDenied);
    refused(
        as_caller(pool.clone(), CODEHUB)
            .await
            .test(OWEN, asked())
            .await,
        Code::PermissionDenied,
    );
    // ada may write a guardrail and no permit.
    let permitting = Asking {
        draft: drafting(pb::PolicyKind::Permit, LEE_WATCHES_BOT),
        ..asked()
    };
    refused(service.test(ADA, permitting).await, Code::PermissionDenied);
    for actions in [Vec::new(), vec!["iam:org.read"; 21]] {
        let asking = of(LEE, ORG, &actions);
        refused(service.test(OWEN, asking).await, Code::InvalidArgument);
    }
    refused(
        service
            .test(OWEN, of(LEE, BOT, &["iam:message.send"]))
            .await,
        Code::InvalidArgument,
    );
    assert_eq!(trials(&pool).await, 0);

    sqlx::query("ALTER TABLE audit_trials RENAME TO audit_trials_gone")
        .execute(&pool)
        .await
        .unwrap();
    refused(service.test(OWEN, asked()).await, Code::Unavailable);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_context_value_goes_to_the_actions_that_declare_it_alone(pool: PgPool) {
    use pb::TrialDecision::Unspecified;
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let asked = |context| Asking {
        context,
        ..of(BOT, BOT, &["iam:bot.read", TOOL])
    };

    let answer = service.test(OWEN, asked(Vec::new())).await.unwrap();
    assert_eq!(answer.answers[1].needs, vec!["tool".to_owned()]);
    assert_eq!(answer.answers[1].now(), Unspecified);
    assert_ne!(answer.answers[0].now(), Unspecified);

    let answer = service
        .test(OWEN, asked(vec![("tool", "shell")]))
        .await
        .unwrap();
    assert!(answer.answers[1].needs.is_empty());
    assert_ne!(answer.answers[1].now(), Unspecified);
}
