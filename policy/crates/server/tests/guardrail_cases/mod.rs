//! Loosening a guardrail whoever loosens it may be under (ADR-0473
//! decision 5).

use server::proto::entity_change::Operation;
use server::proto::{EntityChange as Proposed, EntityUpsert};
use sqlx::PgPool;
use tonic::Code;

use super::*;

const FROZEN: Named = ("Iam::Team", "grn:acme/iam/team/frozen");
const EXEMPT: Named = ("Iam::Team", "grn:acme/iam/team/exempt");
const FORBIDS_FROZEN: &str = r#"forbid (
    principal in Iam::Team::"grn:acme/iam/team/frozen",
    action == Iam::Action::"org.read",
    resource
);"#;
const FORBIDS_ALL_BUT_EXEMPT: &str = r#"forbid (
    principal is Iam::User,
    action == Iam::Action::"org.read",
    resource
) unless { principal in Iam::Team::"grn:acme/iam/team/exempt" };"#;

/// What a member would be once the change was made.
fn member(who: Named, teams: &[Named]) -> Proposed {
    Proposed {
        entity: entity(who),
        sequence: 0,
        operation: Some(Operation::Upsert(EntityUpsert {
            parents: [MEMBERS]
                .iter()
                .chain(teams)
                .copied()
                .filter_map(entity)
                .collect(),
            ..EntityUpsert::default()
        })),
    }
}

/// Puts the named members in their teams.
async fn join(pool: &PgPool, joined: &[(Named, Named)]) {
    let engine = Engine::load().unwrap();
    let mut changes = vec![
        upsert(&engine, FROZEN, Some(ORG), None, &[ORG]),
        upsert(&engine, EXEMPT, Some(ORG), None, &[ORG]),
    ];
    for (who, team) in joined {
        changes.push(
            EntityChange::upsert(
                &engine,
                uid(*who),
                2,
                Upsert {
                    parents: vec![uid(MEMBERS), uid(*team)],
                    ..Upsert::default()
                },
            )
            .unwrap(),
        );
    }
    EntityStore::new(pool.clone(), engine)
        .apply(&changes)
        .await
        .unwrap();
}

impl Platform {
    async fn membership(
        &mut self,
        writer: Named,
        changes: Vec<Proposed>,
    ) -> Result<(), tonic::Status> {
        let request = self.request(pb::CheckMembershipChangeRequest {
            actor: self.bot(),
            askers: self.askers(),
            writer: subject(writer),
            org: ACME.into(),
            needs_carried: self.needs,
            changes,
        });
        self.grpc.check_membership_change(request).await.map(|_| ())
    }
}

async fn standing(service: &mut Platform, slug: &str, source: &str) {
    service
        .create(Some(OWEN), slug, guardrail(source))
        .await
        .unwrap();
    service.activate(Some(OWEN), slug).await.unwrap();
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn leaving_a_team_a_guardrail_is_on_takes_an_owner(pool: PgPool) {
    seed(&pool).await;
    join(&pool, &[(ADA, FROZEN), (KIM, FROZEN), (OWEN, FROZEN)]).await;
    let mut service = platform(pool).await;
    standing(&mut service, "on-frozen", FORBIDS_FROZEN).await;

    let out = vec![member(ADA, &[])];
    refused(
        service.membership(ADA, out.clone()).await,
        Code::PermissionDenied,
    );
    // Asking stored nothing: ada is still under it.
    refused(
        service.deactivate(Some(ADA), "on-frozen").await,
        Code::PermissionDenied,
    );
    // A change that keeps ada under it asks nothing.
    service
        .membership(ADA, vec![member(ADA, &[FROZEN, EXEMPT])])
        .await
        .unwrap();
    // Somebody else's leaving frees no party of the writer's.
    service
        .membership(ADA, vec![member(KIM, &[])])
        .await
        .unwrap();
    // The owner takes itself out.
    service
        .membership(OWEN, vec![member(OWEN, &[])])
        .await
        .unwrap();
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn entering_a_team_a_guardrail_leaves_out_takes_an_owner(pool: PgPool) {
    seed(&pool).await;
    join(&pool, &[]).await;
    let mut service = platform(pool).await;
    standing(&mut service, "all-but-exempt", FORBIDS_ALL_BUT_EXEMPT).await;

    refused(
        service.membership(ADA, vec![member(ADA, &[EXEMPT])]).await,
        Code::PermissionDenied,
    );
    service
        .membership(ADA, vec![member(ADA, &[FROZEN])])
        .await
        .unwrap();
    service
        .membership(OWEN, vec![member(OWEN, &[EXEMPT])])
        .await
        .unwrap();
}

/// A guardrail whose condition on a team is joined to one on what is
/// asked: the change leaves it on the writer for some of what it was on
/// them for, which is a loosening as well.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_that_narrows_a_guardrail_on_the_writer_takes_an_owner(pool: PgPool) {
    const OTHER: Named = ("Iam::Team", "grn:acme/iam/team/other");
    seed(&pool).await;
    join(&pool, &[(KIM, FROZEN)]).await;
    let engine = Engine::load().unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[upsert(&engine, OTHER, Some(ORG), None, &[ORG])])
        .await
        .unwrap();
    let mut service = platform(pool).await;
    let all = r#"forbid (principal is Iam::User, action == Iam::Action::"org.read", resource)"#;
    for (slug, condition) in [
        (
            "exempt-for-one-action",
            r#"unless { principal in Iam::Team::"grn:acme/iam/team/exempt" && action == Iam::Action::"org.read" }"#,
        ),
        (
            "frozen-or-a-resource",
            r#"when { principal in Iam::Team::"grn:acme/iam/team/frozen" || resource == Iam::Org::"grn:root/iam/org/acme" }"#,
        ),
        (
            "exempt-from-a-source",
            r#"unless { principal in Iam::Team::"grn:acme/iam/team/exempt" && context has sourceIp }"#,
        ),
    ] {
        standing(&mut service, slug, &format!("{all} {condition};")).await;
        let change = if slug == "frozen-or-a-resource" {
            (KIM, vec![member(KIM, &[])])
        } else {
            (ADA, vec![member(ADA, &[EXEMPT])])
        };
        refused(
            service.membership(change.0, change.1).await,
            Code::PermissionDenied,
        );
        // A team no condition reads is entered and left as before.
        service
            .membership(ADA, vec![member(ADA, &[OTHER])])
            .await
            .unwrap();
        service
            .membership(KIM, vec![member(KIM, &[FROZEN, OTHER])])
            .await
            .unwrap();
        service.deactivate(Some(OWEN), slug).await.unwrap();
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_that_frees_the_writers_bot_takes_an_owner(pool: PgPool) {
    seed(&pool).await;
    join(&pool, &[]).await;
    let engine = Engine::load().unwrap();
    // A bot ada registered, in the team the guardrail is on.
    let bot = EntityChange::upsert(
        &engine,
        uid(ADA_BOT),
        1,
        Upsert {
            org: Some(uid(ORG)),
            parents: [MEMBERS, ORG, FROZEN].map(uid).to_vec(),
            owner: Some(uid(ADA)),
            ..Upsert::default()
        },
    )
    .unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[bot])
        .await
        .unwrap();
    let mut service = platform(pool).await;
    standing(&mut service, "on-frozen", FORBIDS_FROZEN).await;
    service.behind = Some((ADA_BOT, Vec::new()));

    let freed = Proposed {
        entity: entity(ADA_BOT),
        sequence: 0,
        operation: Some(Operation::Upsert(EntityUpsert {
            org: entity(ORG),
            parents: [MEMBERS, ORG].into_iter().filter_map(entity).collect(),
            owner: entity(ADA),
            ..EntityUpsert::default()
        })),
    };
    refused(
        service.membership(ADA, vec![freed]).await,
        Code::PermissionDenied,
    );
}

const FORBIDS_ADA: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/ada",
    action == Iam::Action::"org.read",
    resource
);"#;
const FORBIDS_KIM: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/kim",
    action == Iam::Action::"org.read",
    resource
);"#;
const FORBIDS_PEOPLE: &str = r#"forbid (
    principal is Iam::User,
    action == Iam::Action::"org.read",
    resource
);"#;

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_guardrail_on_the_writer_is_loosened_by_an_owner_alone(pool: PgPool) {
    seed(&pool).await;
    let mut service = platform(pool).await;
    for (slug, source) in [
        ("on-ada", FORBIDS_ADA),
        ("on-kim", FORBIDS_KIM),
        ("on-people", FORBIDS_PEOPLE),
    ] {
        service
            .create(Some(OWEN), slug, guardrail(source))
            .await
            .unwrap();
        service.activate(Some(OWEN), slug).await.unwrap();
    }

    // Ada is under it: no step that loosens it is ada's.
    refused(
        service.deactivate(Some(ADA), "on-ada").await,
        Code::PermissionDenied,
    );
    refused(
        service.delete(Some(ADA), "on-ada").await,
        Code::PermissionDenied,
    );
    refused(
        service
            .append(Some(ADA), "on-ada", guardrail(FORBIDS_KIM))
            .await,
        Code::PermissionDenied,
    );
    refused(
        service.roll_back(Some(ADA), "on-ada", 1).await,
        Code::PermissionDenied,
    );
    // One on somebody else, and one on everybody, ask nothing more.
    service.deactivate(Some(ADA), "on-kim").await.unwrap();
    service.deactivate(Some(ADA), "on-people").await.unwrap();
    // The owner loosens one that names ada.
    service.deactivate(Some(OWEN), "on-ada").await.unwrap();
}

const CODEHUB_ITSELF: Named = ("Iam::Installation", "grn:acme/iam/installation/codehub");
const FORBIDS_KIM_THE_APP: &str = r#"forbid (
    principal == Iam::User::"grn:acme/iam/user/kim",
    action == Iam::Action::"org.read",
    resource
) unless { principal in Iam::Installation::"grn:acme/iam/installation/codehub" };"#;

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_purge_judges_a_guardrail_that_names_what_goes_as_its_deletion(pool: PgPool) {
    seed(&pool).await;
    let engine = Engine::load().unwrap();
    EntityStore::new(pool.clone(), engine.clone())
        .apply(&[upsert(&engine, CODEHUB_ITSELF, Some(ORG), None, &[ORG])])
        .await
        .unwrap();
    let mut service = platform(pool).await;
    standing(&mut service, "names-the-app", FORBIDS_KIM_THE_APP).await;

    // Kim may delete no policy: the purge takes nothing and names it.
    let refusal = service
        .purge(Some(KIM), ACME, &[CODEHUB_ITSELF])
        .await
        .unwrap_err();
    assert_eq!(refusal.code(), Code::PermissionDenied);
    assert!(
        refusal.message().contains(&policy_of("names-the-app")),
        "{refusal:?}"
    );
    // One of another organization's app leaves it where it is.
    service.keeps_naming = true;
    let purged = service
        .purge(Some(KIM), ACME, &[CODEHUB_ITSELF])
        .await
        .unwrap();
    assert!(purged.is_empty(), "{purged:?}");
    // Who may delete it purges it.
    service.keeps_naming = false;
    let purged = service
        .purge(Some(OWEN), ACME, &[CODEHUB_ITSELF])
        .await
        .unwrap();
    assert_eq!(purged, [policy_of("names-the-app")]);
}
