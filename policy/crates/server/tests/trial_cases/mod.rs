//! `TryPolicy` over the graph `main` runs: what it decides, whom it
//! answers, and what it leaves behind (ADR-0430).

use sqlx::PgPool;
use tonic::{Code, Status};

use super::*;

const NOBODY: Named = ("Iam::User", "grn:acme/iam/user/nobody");
const NO_BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/none");

pub(super) struct Trying {
    pub(super) kind: pb::PolicyKind,
    pub(super) text: &'static str,
    pub(super) policy: String,
    pub(super) subject: Named,
    pub(super) action: &'static str,
    pub(super) resource: Named,
    pub(super) context: Vec<(&'static str, &'static str)>,
}

/// Whether lee may watch the bot, with a permit that says so.
pub(super) fn watching() -> Trying {
    Trying {
        kind: pb::PolicyKind::Permit,
        text: LEE_WATCHES_BOT,
        policy: String::new(),
        subject: LEE,
        action: "iam:bot.watch",
        resource: BOT,
        context: Vec::new(),
    }
}

impl Platform {
    pub(super) async fn attempt(
        &mut self,
        writer: Named,
        trying: Trying,
    ) -> Result<pb::TryPolicyResponse, Status> {
        let request = self.request(pb::TryPolicyRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(writer),
            org: ACME.to_owned(),
            kind: trying.kind.into(),
            text: trying.text.to_owned(),
            policy: trying.policy,
            subject: subject(trying.subject),
            action: Some(Action {
                name: trying.action.to_owned(),
            }),
            resource: Some(Resource {
                r#type: trying.resource.0.to_owned(),
                id: trying.resource.1.to_owned(),
                properties: None,
            }),
            context: trying
                .context
                .into_iter()
                .map(|(key, value)| (key.to_owned(), value.to_owned()))
                .collect(),
        });
        Ok(self.grpc.try_policy(request).await?.into_inner())
    }

    async fn records_of(&mut self, reader: Named) -> Vec<pb::AuditRecord> {
        let request = self.request(pb::ListAuditRecordsRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(reader),
            org: ACME.to_owned(),
            page_size: 0,
            page_token: String::new(),
            policy: String::new(),
        });
        self.grpc
            .list_audit_records(request)
            .await
            .unwrap()
            .into_inner()
            .records
    }
}

async fn count(pool: &PgPool, table: &str) -> i64 {
    sqlx::query_scalar(sqlx::AssertSqlSafe(format!("SELECT count(*) FROM {table}")))
        .fetch_one(pool)
        .await
        .unwrap()
}

fn decided(answer: &pb::TryPolicyResponse) -> (pb::TrialDecision, pb::TrialDecision) {
    (answer.now(), answer.applied())
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_new_policy_is_decided_in_force_stores_nothing_and_is_recorded_as_a_trial(pool: PgPool) {
    use pb::TrialDecision::{Allow, Deny};
    seed(&pool).await;
    let recorder = Recorder::new(pool.clone());
    let mut service = recording_as(pool.clone(), PLATFORM, recorder.clone()).await;
    let policies = count(&pool, "policies").await;
    let records = count(&pool, "audit_records").await;

    for _ in 0..2 {
        let answer = service.attempt(OWEN, watching()).await.unwrap();
        assert_eq!(decided(&answer), (Deny, Allow));
        assert_eq!((answer.problems.len(), answer.needs.len()), (0, 0));
    }

    assert!(!service.watches(LEE).await, "nothing is in force");
    assert!(recorder.settled(std::time::Duration::from_secs(5)).await);
    assert_eq!(count(&pool, "policies").await, policies);
    // What a binary that knows no trial reads and counts is unchanged,
    // past the denial the question above left.
    assert_eq!(count(&pool, "audit_records").await, records + 1);
    let held: String = sqlx::query_scalar("SELECT row_to_json(t)::text FROM audit_trials t")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert!(!held.contains("principal"), "no text is held: {held}");

    let listed = service.records_of(OWEN).await;
    let trial = listed
        .iter()
        .find(|record| record.kind() == pb::AuditRecordKind::Trial)
        .expect("the trial is listed");
    assert_eq!(trial.count, 2);
    assert_eq!(trial.outcome, "tried");
    assert_eq!(
        (trial.subject.as_str(), trial.resource.as_str()),
        (LEE.1, BOT.1)
    );
    assert!(trial.policy_ids.is_empty());
    let by = trial.trial.as_ref().expect("who tried");
    assert_eq!(
        (by.by.as_str(), by.now(), by.applied()),
        (OWEN.1, Deny, Allow)
    );
    let denials = listed
        .iter()
        .filter(|record| record.kind() == pb::AuditRecordKind::Denial)
        .count();
    assert_eq!(denials, 1, "the question's, and none of the trial's");
    assert!(listed.is_sorted_by(|a, b| a.id > b.id));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_next_version_takes_the_place_of_the_default_one(pool: PgPool) {
    use pb::TrialDecision::{Allow, Deny};
    seed(&pool).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "watch", permit(LEE_WATCHES_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "watch").await.unwrap();

    let next = Trying {
        text: KIM_WATCHES_BOT,
        policy: policy_of("watch"),
        ..watching()
    };
    let answer = service.attempt(OWEN, next).await.unwrap();
    assert_eq!(decided(&answer), (Allow, Deny));
    let beside = Trying {
        text: KIM_WATCHES_BOT,
        ..watching()
    };
    let answer = service.attempt(OWEN, beside).await.unwrap();
    assert_eq!(decided(&answer), (Allow, Allow));
    let forbidding = Trying {
        kind: pb::PolicyKind::Guardrail,
        text: NO_ONE_WATCHES_BOT,
        ..watching()
    };
    let answer = service.attempt(ADA, forbidding).await.unwrap();
    assert_eq!(decided(&answer), (Allow, Deny));
    assert!(service.watches(LEE).await, "nothing was replaced");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn what_the_asker_cannot_see_is_answered_as_what_is_not_there(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    // ada may write a guardrail and may not read the bot.
    let hidden = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"bot.read",
    resource
);"#;
    service
        .create(Some(ADA), "hide", guardrail(hidden))
        .await
        .unwrap();
    service.activate(Some(ADA), "hide").await.unwrap();
    let guard = || Trying {
        kind: pb::PolicyKind::Guardrail,
        text: NO_ONE_WATCHES_BOT,
        ..watching()
    };

    let cases: Vec<(Named, Trying)> = vec![
        // Unreadable, absent, another organization's, and unreadable
        // kinds of resource.
        (ADA, guard()),
        (
            ADA,
            Trying {
                resource: NO_BOT,
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                resource: NO_BOT,
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                resource: GLOBEX_ORG,
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                resource: LEE,
                ..guard()
            },
        ),
        // A subject of another organization, and none.
        (
            OWEN,
            Trying {
                subject: GIL,
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                subject: NOBODY,
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                subject: NO_BOT,
                ..guard()
            },
        ),
        (
            ADA,
            Trying {
                subject: BOT,
                resource: ORG,
                action: "iam:org.read",
                ..guard()
            },
        ),
        // A policy of no organization of this one, and one of another
        // kind.
        (
            OWEN,
            Trying {
                policy: policy_of("none"),
                ..guard()
            },
        ),
        (
            OWEN,
            Trying {
                policy: policy_of("lee"),
                ..guard()
            },
        ),
    ];
    let mut messages = Vec::new();
    for (writer, trying) in cases {
        let status = service.attempt(writer, trying).await.unwrap_err();
        assert_eq!(status.code(), Code::NotFound, "{status}");
        messages.push(status.message().to_owned());
    }
    messages.dedup();
    assert_eq!(messages.len(), 1, "one refusal: {messages:?}");

    // Who may not write a policy of the kind is refused as a check is.
    refused(service.attempt(LEE, guard()).await, Code::PermissionDenied);
    refused(
        service.attempt(ADA, watching()).await,
        Code::PermissionDenied,
    );
    refused(
        as_caller(pool.clone(), CODEHUB)
            .await
            .attempt(OWEN, watching())
            .await,
        Code::PermissionDenied,
    );
    assert_eq!(count(&pool, "audit_trials").await, 0);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_text_a_save_would_refuse_and_a_missing_value_decide_nothing(pool: PgPool) {
    use pb::TrialDecision::Unspecified;
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;

    let broken = Trying {
        kind: pb::PolicyKind::Guardrail,
        text: "forbid (principal, action, resource) when { context. };",
        ..watching()
    };
    let answer = service.attempt(ADA, broken).await.unwrap();
    assert_eq!(answer.problems.len(), 1);
    assert_eq!(decided(&answer), (Unspecified, Unspecified));

    let tool = |context| Trying {
        kind: pb::PolicyKind::Guardrail,
        text: NO_ONE_WATCHES_BOT,
        subject: BOT,
        action: "iam:bot.tool-call",
        context,
        ..watching()
    };
    let answer = service.attempt(OWEN, tool(Vec::new())).await.unwrap();
    assert_eq!(answer.needs, vec!["tool".to_owned()]);
    assert_eq!(decided(&answer), (Unspecified, Unspecified));
    assert_eq!(count(&pool, "audit_trials").await, 0);

    let answer = service
        .attempt(OWEN, tool(vec![("tool", "shell")]))
        .await
        .unwrap();
    assert!(answer.needs.is_empty());
    assert_ne!(answer.now(), Unspecified);
    // A bot no user owns is asked about on its own alone.
    let asked: (String, Option<String>) = sqlx::query_as("SELECT subject, actor FROM audit_trials")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert_eq!(asked, (BOT.1.to_owned(), None));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_trial_that_cannot_be_recorded_is_not_answered(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    sqlx::query("ALTER TABLE audit_trials RENAME TO audit_trials_gone")
        .execute(&pool)
        .await
        .unwrap();

    refused(service.attempt(OWEN, watching()).await, Code::Unavailable);
}

/// lee's own bot, which holds the role lee holds.
const OWNED: Named = ("Iam::Bot", "grn:acme/iam/bot/lee-bot");

async fn register_lees_bot(pool: &PgPool) {
    let engine = Engine::load().unwrap();
    let owned = EntityChange::upsert(
        &engine,
        uid(OWNED),
        1,
        Upsert {
            org: Some(uid(ORG)),
            parents: vec![uid(MEMBERS), uid(ORG)],
            owner: Some(uid(LEE)),
            ..Upsert::default()
        },
    )
    .unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[owned])
        .await
        .unwrap();
    let store = PolicyStore::new(pool.clone());
    link(
        &store,
        &engine,
        Role::Member,
        OWNED,
        "grn:acme/iam/policy/lee-bot",
    )
    .await;
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_person_is_not_tried_on_what_a_person_does_only_through_a_bot(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    for (action, context) in [
        ("iam:message.send", None),
        ("iam:bot.tool-call", Some(("tool", "shell"))),
        ("iam:bot.site-reach", Some(("site", "example.com"))),
        ("iam:bot.secret-use", Some(("secret", "key"))),
    ] {
        let asked = Trying {
            action,
            context: context.into_iter().collect(),
            ..watching()
        };
        let status = service.attempt(OWEN, asked).await.unwrap_err();
        assert_eq!(status.code(), Code::InvalidArgument, "{action}: {status}");
        assert_eq!(status.message(), "this action is tried with a bot");
    }
    assert_eq!(count(&pool, "audit_trials").await, 0);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_owned_bot_is_tried_on_its_own_and_for_its_owner(pool: PgPool) {
    use pb::TrialDecision::{Allow, Deny};
    seed(&pool).await;
    register_lees_bot(&pool).await;
    let mut service = platform(pool.clone()).await;
    let reading = |text| Trying {
        kind: pb::PolicyKind::Guardrail,
        text,
        subject: OWNED,
        action: "iam:org.read",
        resource: ORG,
        ..watching()
    };

    let not_lee = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/lee",
    action == Iam::Action::"org.read",
    resource
);"#;
    let answer = service.attempt(ADA, reading(not_lee)).await.unwrap();
    assert_eq!(decided(&answer), (Allow, Allow), "on its own");
    let for_owner = answer.for_owner.expect("it differs for the owner");
    assert_eq!((for_owner.now(), for_owner.applied()), (Allow, Deny));
    assert_eq!(count(&pool, "audit_trials").await, 2);

    let neither = service
        .attempt(ADA, reading(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    assert_eq!(decided(&neither), (Allow, Allow));
    assert!(neither.for_owner.is_none(), "one answer where both agree");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_text_naming_what_the_asker_cannot_read_is_answered_as_what_is_not_there(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let hidden = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"bot.read",
    resource
);"#;
    service
        .create(Some(ADA), "hide", guardrail(hidden))
        .await
        .unwrap();
    service.activate(Some(ADA), "hide").await.unwrap();
    service
        .create(Some(OWEN), "named", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();
    let asking = |text| Trying {
        kind: pb::PolicyKind::Guardrail,
        text,
        action: "iam:org.read",
        resource: ORG,
        ..watching()
    };
    let clean = r#"forbid (principal, action == Iam::Action::"org.read", resource);"#;
    service.attempt(ADA, asking(clean)).await.unwrap();

    // The bot ada may not read, a page that is not there, its listing,
    // and a listing whose name says no page.
    for text in [
        NO_ONE_WATCHES_BOT,
        r#"forbid (principal, action, resource in Iam::Document::"grn:acme/iam/document/none");"#,
        r#"forbid (principal in Iam::Listing::"grn:acme/iam/listing/none-view", action, resource);"#,
        r#"forbid (principal in Iam::Listing::"grn:acme/iam/listing/none", action, resource);"#,
        r#"forbid (principal == Iam::User::"grn:acme/iam/user/nobody", action, resource);"#,
    ] {
        let status = service.attempt(ADA, asking(text)).await.unwrap_err();
        assert_eq!(status.code(), Code::NotFound, "{text}: {status}");
    }
    // The text that would be replaced names it too.
    let replacing = Trying {
        policy: policy_of("named"),
        ..asking(clean)
    };
    let status = service.attempt(ADA, replacing).await.unwrap_err();
    assert_eq!(status.code(), Code::NotFound, "{status}");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_the_asker_cannot_read_is_not_tried_in_its_place(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let hidden = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"policy.read",
    resource
);"#;
    service
        .create(Some(ADA), "hide", guardrail(hidden))
        .await
        .unwrap();
    service.activate(Some(ADA), "hide").await.unwrap();
    for policy in ["hide", "none"] {
        let replacing = Trying {
            kind: pb::PolicyKind::Guardrail,
            text: r#"forbid (principal, action == Iam::Action::"org.read", resource);"#,
            policy: policy_of(policy),
            action: "iam:org.read",
            resource: ORG,
            ..watching()
        };
        let status = service.attempt(ADA, replacing).await.unwrap_err();
        assert_eq!(status.code(), Code::NotFound, "{policy}: {status}");
    }
}

/// Whether ada's trial of `text` over the organization is answered, a
/// text that is refused being answered as what is not there.
async fn ada_tries(service: &mut Platform, text: &'static str) -> Result<(), Code> {
    let trying = Trying {
        kind: pb::PolicyKind::Guardrail,
        text,
        action: "iam:org.read",
        resource: ORG,
        ..watching()
    };
    match service.attempt(ADA, trying).await {
        Ok(answer) => {
            assert!(answer.problems.is_empty(), "{text}: {:?}", answer.problems);
            Ok(())
        }
        Err(status) => Err(status.code()),
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_name_in_a_list_or_a_condition_is_read_as_one_in_the_scope(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let listed = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal in [Iam::User::"grn:acme/iam/user/lee", Iam::User::"grn:acme/iam/user/ada"] };"#;
    let listing_a_stranger = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal in [Iam::User::"grn:acme/iam/user/lee", Iam::User::"grn:acme/iam/user/nobody"] };"#;
    let conditioned = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal == Iam::User::"grn:acme/iam/user/lee" };"#;
    let conditioning_on_a_stranger = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal == Iam::User::"grn:acme/iam/user/nobody" };"#;

    for readable in [listed, conditioned] {
        ada_tries(&mut service, readable).await.unwrap();
    }
    for absent in [listing_a_stranger, conditioning_on_a_stranger] {
        assert_eq!(
            ada_tries(&mut service, absent).await,
            Err(Code::NotFound),
            "{absent}"
        );
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn members_are_read_as_their_organization_and_a_kind_nothing_reads_is_refused(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool.clone()).await;
    let own = r#"forbid (principal in Iam::OrgMembers::"grn:root/iam/org/acme", action == Iam::Action::"org.read", resource);"#;
    let unreadable = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal == Iam::App::"grn:acme/iam/app/a" };"#;

    ada_tries(&mut service, own).await.unwrap();
    assert_eq!(
        ada_tries(&mut service, unreadable).await,
        Err(Code::NotFound)
    );

    // Nor is such a kind tried against, by one who reads everything.
    let against = Trying {
        resource: MEMBERS,
        ..watching()
    };
    let status = service.attempt(OWEN, against).await.unwrap_err();
    assert_eq!(status.code(), Code::NotFound, "{status}");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_instance_is_read_as_its_installation(pool: PgPool) {
    const INSTANCE: Named = ("Iam::Instance", "grn:acme/iam/instance/one");
    seed(&pool).await;
    let engine = Engine::load().unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[
            upsert(&engine, INSTALLATION, Some(ORG), None, &[MEMBERS, ORG]),
            upsert(&engine, INSTANCE, Some(ORG), None, &[INSTALLATION]),
        ])
        .await
        .unwrap();
    let mut service = platform(pool.clone()).await;
    let named = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal in Iam::Instance::"grn:acme/iam/instance/one" };"#;
    let absent = r#"forbid (principal, action == Iam::Action::"org.read", resource)
        unless { principal in Iam::Instance::"grn:acme/iam/instance/none" };"#;

    ada_tries(&mut service, named).await.unwrap();
    assert_eq!(ada_tries(&mut service, absent).await, Err(Code::NotFound));

    service
        .create(Some(OWEN), "inst", guardrail(NO_ONE_READS_INSTALLATION))
        .await
        .unwrap();
    service.activate(Some(OWEN), "inst").await.unwrap();

    assert_eq!(ada_tries(&mut service, named).await, Err(Code::NotFound));
}
