//! A team's grant is a link the platform alone writes, under an
//! identifier reserved to it, and it reaches whoever the team holds
//! as a parent, people and bots alike, for as long as it does
//! (ADR-0363), against the graph `main` runs.

use super::*;

const ENG: Named = ("Iam::Team", "grn:acme/iam/group/eng");
const OPS: Named = ("Iam::Team", "grn:acme/iam/group/ops");
const WEB: Named = ("Iam::Project", "grn:acme/iam/project/web");
const GLOBEX_WEB: Named = ("Iam::Project", "grn:globex/iam/project/web");

fn org() -> OrgGrn {
    OrgGrn::new(ACME)
}

/// The slug of the identifier the platform names `team`'s grant of
/// `role` on `on` by.
fn slug_of(role: Role, team: Named, on: Named) -> String {
    grant::team_link_policy(&org(), role, team.1, on)
        .rsplit('/')
        .next()
        .unwrap()
        .to_owned()
}

/// A grant of `role` to `principal` on `resource`, in the scope a
/// grant on that resource takes.
fn granted(role: Role, principal: Named, resource: Named) -> PolicyBody {
    let scope = if resource.0 == "Iam::Org" {
        pb::RoleScope::Organization
    } else {
        pb::RoleScope::TeamOrProject
    };
    PolicyBody {
        body: Some(Wire::RoleLink(pb::RoleLink {
            role: match role {
                Role::Owner => pb::Role::Owner,
                Role::Admin => pb::Role::Admin,
                Role::Member => pb::Role::Member,
                Role::Worker => pb::Role::Worker,
            }
            .into(),
            scope: scope.into(),
            principal: entity(principal),
            resource: entity(resource),
        })),
    }
}

/// Feeds `who` at `sequence` as a member of the organization and of
/// `teams`, so a later sequence replaces what it is in.
async fn feed(pool: &PgPool, sequence: i64, who: Named, teams: &[Named]) {
    let engine = Engine::load().unwrap();
    let mut parents = vec![uid(MEMBERS)];
    if who.0 == "Iam::Bot" {
        parents.push(uid(ORG));
    }
    parents.extend(teams.iter().copied().map(uid));
    let change = EntityChange::upsert(
        &engine,
        uid(who),
        sequence,
        Upsert {
            org: (who.0 == "Iam::Bot").then(|| uid(ORG)),
            parents,
            ..Upsert::default()
        },
    )
    .unwrap();
    EntityStore::new(pool.clone(), engine)
        .apply(&[change])
        .await
        .unwrap();
}

async fn seed_teams(pool: &PgPool) {
    let engine = Engine::load().unwrap();
    let changes = [
        upsert(&engine, ENG, Some(ORG), None, &[ORG]),
        upsert(&engine, OPS, Some(ORG), None, &[ORG]),
        upsert(&engine, WEB, Some(ORG), None, &[ORG]),
    ];
    EntityStore::new(pool.clone(), engine)
        .apply(&changes)
        .await
        .unwrap();
}

impl Platform {
    async fn allows(&mut self, who: Named, action: &str, on: Named) -> bool {
        let request = self.request(EvaluateRequest {
            subject: subject(who),
            action: Some(Action {
                name: action.into(),
            }),
            resource: Some(Resource {
                r#type: on.0.into(),
                id: on.1.into(),
                properties: None,
            }),
            context: None,
            read: 0,
            probe: false,
            without_permits: false,
            actor: None,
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

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_platform_alone_writes_a_teams_grant_under_the_identifier_that_names_it(pool: PgPool) {
    seed(&pool).await;
    seed_teams(&pool).await;
    let mut service = platform(pool).await;

    // Control: a grant on the organization and one on a project are
    // written, made effective and removed.
    for (role, on) in [(Role::Admin, ORG), (Role::Member, WEB)] {
        let slug = slug_of(role, ENG, on);
        service
            .create(None, &slug, granted(role, ENG, on))
            .await
            .unwrap();
        service.activate(None, &slug).await.unwrap();
        service.delete(None, &slug).await.unwrap();
    }

    let eng_admin = slug_of(Role::Admin, ENG, ORG);
    let refused_bodies = [
        // Another role or another team than the identifier's.
        (eng_admin.clone(), granted(Role::Member, ENG, ORG)),
        (eng_admin.clone(), granted(Role::Admin, OPS, ORG)),
        // A team is not given the owner role.
        (
            slug_of(Role::Owner, ENG, ORG),
            granted(Role::Owner, ENG, ORG),
        ),
        // A person or a bot is not a team.
        (
            slug_of(Role::Admin, LEE, ORG),
            granted(Role::Admin, LEE, ORG),
        ),
        (
            slug_of(Role::Admin, BOT, ORG),
            granted(Role::Admin, BOT, ORG),
        ),
        // A grant is on the organization or a project of it.
        (
            slug_of(Role::Admin, ENG, OPS),
            granted(Role::Admin, ENG, OPS),
        ),
    ];
    for (slug, body) in refused_bodies {
        refused(
            service.create(None, &slug, body).await,
            Code::PermissionDenied,
        );
    }
    // Another organization's project is refused before the identifier
    // is read, as any link naming it is.
    refused(
        service
            .create(
                None,
                &slug_of(Role::Admin, ENG, GLOBEX_WEB),
                granted(Role::Admin, ENG, GLOBEX_WEB),
            )
            .await,
        Code::InvalidArgument,
    );
    // A writer is refused the platform's identifier.
    refused(
        service
            .create(Some(OWEN), &eng_admin, granted(Role::Admin, ENG, ORG))
            .await,
        Code::PermissionDenied,
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_teams_grant_reaches_the_people_and_bots_in_it_and_leaves_one_taken_out(pool: PgPool) {
    seed(&pool).await;
    seed_teams(&pool).await;
    feed(&pool, 2, LEE, &[ENG]).await;
    feed(&pool, 2, BOT, &[ENG]).await;
    let mut service = platform(pool.clone()).await;

    // Before the grant a member does not update the organization.
    assert!(!service.allows(LEE, "iam:org.update", ORG).await);

    let slug = slug_of(Role::Admin, ENG, ORG);
    service
        .create(None, &slug, granted(Role::Admin, ENG, ORG))
        .await
        .unwrap();
    service.activate(None, &slug).await.unwrap();

    assert!(service.allows(LEE, "iam:org.update", ORG).await);
    assert!(service.allows(BOT, "iam:org.update", ORG).await);
    // Control: a member outside the team holds nothing of it.
    assert!(!service.allows(KIM, "iam:org.update", ORG).await);

    // Taken out of the team, the next feed of them ends the role.
    feed(&pool, 3, LEE, &[]).await;
    feed(&pool, 3, BOT, &[]).await;
    assert!(!service.allows(LEE, "iam:org.update", ORG).await);
    assert!(!service.allows(BOT, "iam:org.update", ORG).await);

    // Put back, and the grant removed, the role ends as well.
    feed(&pool, 4, LEE, &[ENG]).await;
    assert!(service.allows(LEE, "iam:org.update", ORG).await);
    service.delete(None, &slug).await.unwrap();
    assert!(!service.allows(LEE, "iam:org.update", ORG).await);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_teams_grant_on_a_project_holds_on_that_project_alone(pool: PgPool) {
    seed(&pool).await;
    seed_teams(&pool).await;
    feed(&pool, 2, KIM, &[ENG]).await;
    let mut service = platform(pool).await;

    let slug = slug_of(Role::Admin, ENG, WEB);
    service
        .create(None, &slug, granted(Role::Admin, ENG, WEB))
        .await
        .unwrap();
    service.activate(None, &slug).await.unwrap();

    assert!(service.allows(KIM, "iam:project.update", WEB).await);
    assert!(!service.allows(KIM, "iam:org.update", ORG).await);
}
