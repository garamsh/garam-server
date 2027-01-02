//! A call a bot makes for its writer is asked of the writer, the bot and
//! each of who asked that bot (ADR-0473 decisions 2 and 17).

use sqlx::PgPool;
use tonic::{Code, Status};

use super::check_cases::text;
use super::permission_cases::of;
use super::trial_cases::watching;
use super::*;

/// A bot of the organization, with no owner.
const OTHER_BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/other-bot");
const OWEN_BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/owen-bot");
/// Hides the bot from ada alone, who may still write rules.
const ADA_READS_NO_BOT: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"bot.read",
    resource == Iam::Bot::"grn:acme/iam/bot/bot"
);"#;

/// Registers `bot` for `owner`, or for the organization with none, and
/// links it `role`, for one it is given.
pub(super) async fn bot_of(pool: &PgPool, bot: Named, owner: Option<Named>, role: Option<Role>) {
    let engine = Engine::load().unwrap();
    let registered = EntityChange::upsert(
        &engine,
        uid(bot),
        2,
        Upsert {
            org: Some(uid(ORG)),
            parents: vec![uid(MEMBERS), uid(ORG)],
            owner: owner.map(uid),
            ..Upsert::default()
        },
    )
    .unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[registered])
        .await
        .unwrap();
    if let Some(role) = role {
        let grn = bot.1.replace("/bot/", "/policy/of-");
        link(&PolicyStore::new(pool.clone()), &engine, role, bot, &grn).await;
    }
}

/// Every call that names a writer, made by `writer` of what stands
/// already, each with its answer.
async fn every_call(service: &mut Platform, writer: Named) -> Vec<(&'static str, Option<Status>)> {
    let by = Some(writer);
    let quiet = || guardrail(NO_ONE_READS_BOT);
    let guard = pb::PolicyKind::Guardrail;
    vec![
        ("create", service.create(by, "more", quiet()).await.err()),
        ("append", service.append(by, "stands", quiet()).await.err()),
        ("activate", service.activate(by, "stands").await.err()),
        ("roll back", service.roll_back(by, "stands", 1).await.err()),
        ("rename", service.rename(by, "stands", "hush").await.err()),
        ("deactivate", service.deactivate(by, "stands").await.err()),
        (
            "get",
            service.get(by, ACME, &policy_of("stands")).await.err(),
        ),
        ("list", service.list(by, ACME).await.err()),
        (
            "check",
            service
                .check(writer, ACME, guard, text(NO_ONE_READS_BOT))
                .await
                .err(),
        ),
        (
            "try",
            service
                .attempt(
                    writer,
                    trial_cases::Trying {
                        kind: guard,
                        text: NO_ONE_READS_BOT,
                        ..watching()
                    },
                )
                .await
                .err(),
        ),
        (
            "test",
            service
                .test(writer, of(LEE, BOT, &["iam:bot.read"]))
                .await
                .err(),
        ),
        ("audit", service.audit(by, ACME).await.err()),
        ("access", service.access(writer, None, 101).await.err()),
        ("delete", service.delete(by, "stands").await.err()),
    ]
}

fn says(status: &Status, reason: &str) -> bool {
    String::from_utf8_lossy(status.details()).contains(reason)
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn every_call_is_refused_where_one_party_is_denied_and_no_asker_is_named(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, ADA_BOT, Some(ADA), Some(Role::Admin)).await;
    bot_of(&pool, OWEN_BOT, Some(OWEN), None).await;
    bot_of(&pool, LEE_BOT, Some(LEE), Some(Role::Admin)).await;
    bot_of(&pool, OTHER_BOT, None, Some(Role::Admin)).await;
    let mut service = platform(pool).await;
    service
        .create(Some(OWEN), "stands", guardrail(NO_ONE_WATCHES_BOT))
        .await
        .unwrap();

    for (writer, bot, askers, denied) in [
        (LEE, LEE_BOT, vec![OWEN], ""),
        (OWEN, OWEN_BOT, vec![ADA], "BOT_DENIED"),
        (ADA, ADA_BOT, vec![KIM], "ASKER_DENIED"),
        (ADA, ADA_BOT, vec![KIM, OWEN], "ASKER_DENIED"),
        (ADA, ADA_BOT, vec![OWEN, LEE], "ASKER_DENIED"),
        (ADA, ADA_BOT, vec![OWEN, OWEN_BOT], "ASKER_DENIED"),
        (ORG, OTHER_BOT, vec![OWEN, KIM], "ASKER_DENIED"),
    ] {
        service.behind = Some((bot, askers.clone()));
        for (call, refusal) in every_call(&mut service, writer).await {
            let case = format!("{call} by {writer:?}, asked by {askers:?}");
            let status = refusal.unwrap_or_else(|| panic!("accepted: {case}"));
            assert_eq!(status.code(), Code::PermissionDenied, "{case}: {status}");
            if denied.is_empty() {
                assert!(status.message().contains(writer.1), "{case}: {status}");
                assert!(status.details().is_empty(), "{case}");
                continue;
            }
            assert!(says(&status, denied), "{case}: {status:?}");
            for asker in &askers {
                assert!(!status.message().contains(asker.1), "{case}: {status}");
                assert!(!says(&status, asker.1), "{case}");
            }
        }
    }

    for (writer, bot, askers) in [
        (ADA, ADA_BOT, vec![OWEN, ADA]),
        (ORG, OTHER_BOT, vec![OWEN]),
    ] {
        service.behind = Some((bot, askers));
        for (call, refusal) in every_call(&mut service, writer).await {
            assert!(refusal.is_none(), "{call} by {writer:?}: {refusal:?}");
        }
        service.behind = None;
        for slug in ["stands", "more"] {
            let _ = service.delete(Some(OWEN), slug).await;
        }
        service
            .create(Some(OWEN), "stands", guardrail(NO_ONE_WATCHES_BOT))
            .await
            .unwrap();
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_role_and_a_permit_are_given_only_by_parties_who_all_may(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, OWEN_BOT, Some(OWEN), Some(Role::Admin)).await;
    let mut service = platform(pool.clone()).await;
    let watching = || permit(LEE_WATCHES_BOT);
    let owner = || role_link(Role::Owner, KIM);
    let refused_of = |answer: Result<(), Status>, reason: &str| {
        let status = answer.unwrap_err();
        assert_eq!(status.code(), Code::PermissionDenied, "{status}");
        assert!(says(&status, reason), "{status:?}");
        assert!(!status.message().contains(ADA.1), "{status}");
    };

    // An administrator holds neither the owner's role nor the right.
    service.behind = Some((OWEN_BOT, vec![OWEN]));
    refused_of(
        service.create(Some(OWEN), "rises", owner()).await,
        "BOT_DENIED",
    );
    refused_of(
        service.create(Some(OWEN), "watch", watching()).await,
        "BOT_DENIED",
    );
    let engine = Engine::load().unwrap();
    let store = PolicyStore::new(pool);
    let both = "grn:acme/iam/policy/owen-bot-owns";
    link(&store, &engine, Role::Owner, OWEN_BOT, both).await;
    service.behind = Some((OWEN_BOT, vec![OWEN, ADA]));
    refused_of(
        service.create(Some(OWEN), "rises", owner()).await,
        "ASKER_DENIED",
    );
    refused_of(
        service.create(Some(OWEN), "watch", watching()).await,
        "ASKER_DENIED",
    );
    refused_of(
        service
            .check(OWEN, ACME, pb::PolicyKind::Permit, text(LEE_WATCHES_BOT))
            .await
            .map(|_| ()),
        "ASKER_DENIED",
    );
    refused_of(
        service
            .attempt(OWEN, trial_cases::watching())
            .await
            .map(|_| ()),
        "ASKER_DENIED",
    );

    service.behind = Some((OWEN_BOT, vec![OWEN]));
    service.create(Some(OWEN), "rises", owner()).await.unwrap();
    service
        .create(Some(OWEN), "watch", watching())
        .await
        .unwrap();
    let written = service.get(Some(OWEN), ACME, &policy_of("watch")).await;
    assert_eq!(written.unwrap().versions[0].created_by, OWEN.1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_trial_shows_nothing_one_who_asked_cannot_read(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, OWEN_BOT, Some(OWEN), Some(Role::Owner)).await;
    let mut service = platform(pool.clone()).await;
    service
        .create(Some(OWEN), "hidden", guardrail(ADA_READS_NO_BOT))
        .await
        .unwrap();
    service.activate(Some(OWEN), "hidden").await.unwrap();
    let asking = || of(LEE, BOT, &["iam:bot.read"]);

    service.behind = Some((OWEN_BOT, vec![OWEN, ADA]));
    refused(service.test(OWEN, asking()).await, Code::NotFound);

    service.behind = Some((OWEN_BOT, vec![OWEN]));
    service.test(OWEN, asking()).await.unwrap();
    let by: Vec<String> = sqlx::query_scalar("SELECT DISTINCT asker FROM audit_trials")
        .fetch_all(&pool)
        .await
        .unwrap();
    assert_eq!(by, [OWEN_BOT.1], "the bot tried");
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_organizations_bot_is_asked_with_who_asked_it_and_the_organization_is_not(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, BOT, None, Some(Role::Admin)).await;
    bot_of(&pool, ADA_BOT, Some(ADA), Some(Role::Admin)).await;
    bot_of(&pool, OTHER_BOT, None, Some(Role::Admin)).await;
    let mut service = platform(pool).await;
    let admin = || role_link(Role::Admin, KIM);

    service.behind = Some((BOT, vec![ADA]));
    service.create(Some(ORG), "rises", admin()).await.unwrap();
    service.behind = Some((BOT, vec![ADA, LEE]));
    refused(
        service.create(Some(ORG), "again", admin()).await,
        Code::PermissionDenied,
    );

    // It is nobody's word alone: a person who asked is stated.
    service.behind = Some((BOT, vec![OTHER_BOT]));
    refused(
        service.create(Some(ORG), "none", admin()).await,
        Code::InvalidArgument,
    );
    service.behind = Some((BOT, Vec::new()));
    refused(
        service.create(Some(ORG), "none", admin()).await,
        Code::InvalidArgument,
    );
    service.behind = None;
    refused(
        service.create(Some(ORG), "none", admin()).await,
        Code::InvalidArgument,
    );
    // Another's bot is not the organization's, nor is it a person's.
    service.behind = Some((ADA_BOT, vec![ADA]));
    for writer in [ORG, OWEN] {
        refused(
            service.create(Some(writer), "none", admin()).await,
            Code::InvalidArgument,
        );
    }
    service.behind = Some((BOT, vec![ADA]));
    refused(
        service.create(Some(GLOBEX_ORG), "none", admin()).await,
        Code::PermissionDenied,
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn who_asked_is_stated_of_a_bot_that_acts_and_is_twenty_at_the_most(pool: PgPool) {
    seed(&pool).await;
    bot_of(&pool, ADA_BOT, Some(ADA), Some(Role::Admin)).await;
    bot_of(&pool, OWEN_BOT, Some(OWEN), Some(Role::Admin)).await;
    bot_of(&pool, BOT, None, Some(Role::Admin)).await;
    let mut service = platform(pool).await;
    let asked = |service: &Platform, writer, actor: bool, askers: Vec<Subject>| {
        service.request(pb::ListPoliciesRequest {
            writer,
            org: ACME.into(),
            bodies: false,
            actor: service.bot().filter(|_| actor),
            askers,
        })
    };
    service.behind = Some((ADA_BOT, Vec::new()));
    let ada = || subject(ADA);
    let people = |count: usize| -> Vec<Subject> {
        (0..count)
            .map(|n| Subject {
                r#type: "Iam::User".into(),
                id: format!("grn:acme/iam/user/{n}"),
            })
            .collect()
    };

    for (writer, actor, askers, code) in [
        (ada(), false, vec![ada().unwrap()], Code::InvalidArgument),
        (ada(), true, people(21), Code::InvalidArgument),
        // As many as may stand behind a call, none of whom holds a role.
        (ada(), true, people(20), Code::PermissionDenied),
        (
            ada(),
            true,
            vec![subject(INSTALLATION).unwrap()],
            Code::InvalidArgument,
        ),
        (
            ada(),
            true,
            vec![Subject {
                r#type: "Iam::User".into(),
                id: format!("grn:acme/iam/user/{}", "n".repeat(2048)),
            }],
            Code::InvalidArgument,
        ),
        // The bot that acts is behind no call of its own, and another is
        // named with whom it acts for.
        (
            ada(),
            true,
            vec![ada().unwrap(), subject(ADA_BOT).unwrap()],
            Code::InvalidArgument,
        ),
        (
            ada(),
            true,
            vec![ada().unwrap(), subject(OWEN_BOT).unwrap()],
            Code::InvalidArgument,
        ),
        (
            ada(),
            true,
            vec![ada().unwrap(), subject(LEE_BOT).unwrap()],
            Code::InvalidArgument,
        ),
        (None, true, Vec::new(), Code::PermissionDenied),
    ] {
        let request = asked(&service, writer, actor, askers.clone());
        let answered = service.grpc.list_policies(request).await;
        refused(answered.map(|_| askers.len()), code);
    }
    for askers in [
        vec![ada().unwrap(); 20],
        vec![subject(OWEN).unwrap(), subject(OWEN_BOT).unwrap()],
        // An organization's own bot acts for no person.
        vec![ada().unwrap(), subject(BOT).unwrap()],
    ] {
        let request = asked(&service, ada(), true, askers);
        service.grpc.list_policies(request).await.unwrap();
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_and_a_denial_are_recorded_with_the_bot_and_who_asked(pool: PgPool) {
    type Row = (String, String, Option<String>, Option<String>, Vec<String>);
    seed(&pool).await;
    bot_of(&pool, ADA_BOT, Some(ADA), Some(Role::Admin)).await;
    let recorder = Recorder::new(pool.clone());
    let mut service = recording_as(pool.clone(), PLATFORM, recorder.clone()).await;
    let quiet = || guardrail(NO_ONE_READS_BOT);

    service.behind = Some((ADA_BOT, vec![OWEN, ADA, OWEN]));
    service.create(Some(ADA), "quiet", quiet()).await.unwrap();
    service.behind = Some((ADA_BOT, vec![OWEN, KIM]));
    for _ in 0..2 {
        refused(
            service.create(Some(ADA), "more", quiet()).await,
            Code::PermissionDenied,
        );
    }
    // The same denial of another who asked is a record of its own.
    service.behind = Some((ADA_BOT, vec![LEE]));
    refused(
        service.create(Some(ADA), "more", quiet()).await,
        Code::PermissionDenied,
    );
    service.behind = Some((ADA_BOT, vec![OWEN]));
    service.purge(Some(ADA), ACME, &[BOT]).await.unwrap();

    assert!(recorder.settled(std::time::Duration::from_secs(5)).await);
    let mut rows: Vec<Row> = sqlx::query_as(
        "SELECT outcome, action, subject, actor, askers FROM audit_records
         WHERE subject = $1 ORDER BY id",
    )
    .bind(ADA.1)
    .fetch_all(&pool)
    .await
    .unwrap();
    rows.sort();
    let row = |outcome: &str, action: &str, askers: &[Named]| -> Row {
        (
            outcome.into(),
            action.into(),
            Some(ADA.1.into()),
            Some(ADA_BOT.1.into()),
            askers.iter().map(|asker| asker.1.into()).collect(),
        )
    };
    assert_eq!(
        rows,
        [
            row("created", "iam:policy.create", &[ADA, OWEN]),
            row("deny", "iam:policy.create", &[KIM, OWEN]),
            row("deny", "iam:policy.create", &[LEE]),
            row("removed", "iam:policy.delete", &[OWEN]),
        ]
    );
}
