//! The store against Postgres: `make -C policy stack-up suites`.

#![cfg(test)]

use std::collections::BTreeSet;
use std::str::FromStr;

use cedar_policy::{EntityId, EntityTypeName, EntityUid, PolicyId};
use decision::{
    BatchSource, Engine, EntityRef, EntitySource, Evaluation, OrgGrn, OrgPolicies, Outcome,
    PolicySource, Role, RoleLink, RoleScope,
};
use entity::{Applied, EntityChange, EntityStore, Upsert};
use serde_json::json;
use sqlx::PgPool;

type Named = (&'static str, &'static str);

const ACME: &str = "grn:root/iam/org/acme";
const ORG: Named = ("Iam::Org", ACME);
const MEMBERS: Named = ("Iam::OrgMembers", ACME);
const ENG: Named = ("Iam::Team", "grn:acme/iam/group/eng");
const LEE: Named = ("Iam::User", "grn:acme/iam/user/lee");
const OUTSIDER: Named = ("Iam::User", "grn:acme/iam/user/outsider");
const BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/bot");
const REPO: Named = ("Codehub::Repo", "grn:acme/codehub/repo/1");
const GONE: Named = ("Codehub::Repo", "grn:acme/codehub/repo/2");

fn uid(named: Named) -> EntityUid {
    EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(named.0).unwrap(),
        EntityId::new(named.1),
    )
}

fn upsert(named: Named, sequence: i64, org: Option<Named>, parents: &[Named]) -> EntityChange {
    change(named, sequence, org, None, parents)
}

fn change(
    named: Named,
    sequence: i64,
    org: Option<Named>,
    members: Option<Named>,
    parents: &[Named],
) -> EntityChange {
    EntityChange::upsert(
        &Engine::load().unwrap(),
        uid(named),
        sequence,
        Upsert {
            org: org.map(uid),
            members: members.map(uid),
            parents: parents.iter().copied().map(uid).collect(),
            ..Upsert::default()
        },
    )
    .unwrap()
}

fn delete(named: Named, sequence: i64) -> EntityChange {
    EntityChange::delete(uid(named), sequence)
}

/// An organization, a team, a member, a team-only user and a bot. The
/// channel names its organization by attribute and holds no parent, so
/// only the attribute leads a slice to it.
fn organization() -> Vec<EntityChange> {
    vec![
        upsert(MEMBERS, 1, None, &[]),
        change(ORG, 1, Some(ORG), Some(MEMBERS), &[]),
        upsert(ENG, 1, Some(ORG), &[ORG]),
        upsert(LEE, 1, None, &[MEMBERS, ENG]),
        upsert(OUTSIDER, 1, None, &[ENG]),
        upsert(BOT, 1, Some(ORG), &[MEMBERS, ORG, ENG]),
        upsert(REPO, 1, Some(ORG), &[]),
    ]
}

async fn store(pool: PgPool) -> EntityStore {
    let store = EntityStore::new(pool, Engine::load().unwrap());
    store.apply(&organization()).await.unwrap();
    store
}

fn holds(slice: &decision::EntitySlice, named: Named) -> bool {
    slice.entities.get(&uid(named)).is_some()
}

fn names(of: &[Named]) -> BTreeSet<String> {
    of.iter().map(|named| uid(*named).to_string()).collect()
}

/// What a slice holds of the store, and not the actions, which every
/// slice has from the schema.
fn stored(slice: &decision::EntitySlice) -> BTreeSet<String> {
    slice
        .entities
        .iter()
        .map(cedar_policy::Entity::uid)
        .filter(|uid| uid.type_name().basename() != "Action")
        .map(|uid| uid.to_string())
        .collect()
}

/// Holds only the worker links the platform writes for live bots
/// (ADR-0351), so what a bot may send is the role's and the slice
/// alone decides who is inside the organization.
struct Workers(&'static [Named]);

impl PolicySource for Workers {
    async fn active(&self, _: &OrgGrn) -> Result<OrgPolicies, decision::Cause> {
        Ok(OrgPolicies {
            links: self
                .0
                .iter()
                .map(|&bot| RoleLink {
                    id: PolicyId::new(format!("link-worker-{}", bot.1)),
                    role: Role::Worker,
                    scope: RoleScope::Organization,
                    principal: uid(bot),
                    resource: uid(ORG),
                })
                .collect(),
            ..OrgPolicies::default()
        })
    }
}

fn message(from: Named, to: Named) -> Evaluation<'static> {
    Evaluation {
        subject: EntityRef {
            entity_type: from.0,
            id: from.1,
        },
        action: "iam:message.send",
        resource: EntityRef {
            entity_type: to.0,
            id: to.1,
        },
        context: json!({}),
    }
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_slice_holds_each_resources_org_and_org_members(pool: PgPool) {
    let store = store(pool).await;

    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();

    assert_eq!(slice.org, Some(OrgGrn::new(ACME)));
    for held in [LEE, REPO, ORG, MEMBERS, ENG] {
        assert!(holds(&slice, held), "{held:?}");
    }
    assert!(!holds(&slice, OUTSIDER), "a slice holds no other member");

    // No parent of the asker leads to these: only the resource does.
    let stranger: Named = ("Iam::User", "grn:globex/iam/user/stranger");
    store
        .apply(&[upsert(stranger, 1, None, &[])])
        .await
        .unwrap();
    let slice = store.read_slice(&uid(stranger), &uid(REPO)).await.unwrap();
    assert!(holds(&slice, ORG));
    assert!(holds(&slice, MEMBERS));
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_slice_decides_a_member_in_and_a_team_only_user_out(pool: PgPool) {
    let store = store(pool).await;
    let engine = Engine::load().unwrap();
    const PEER: Named = ("Iam::Bot", "grn:acme/iam/bot/peer");
    const STRANGER: Named = ("Iam::Bot", "grn:acme/iam/bot/stranger");
    let (peer, stranger) = (PEER, STRANGER);
    // Both hold the worker link: only the slice tells them apart.
    let workers = Workers(&[PEER, STRANGER]);
    let more = [
        upsert(peer, 1, Some(ORG), &[MEMBERS, ORG]),
        upsert(stranger, 1, Some(ORG), &[ENG]),
    ];
    store.apply(&more).await.unwrap();

    let member = engine
        .evaluate(&workers, &store, &message(peer, BOT))
        .await
        .unwrap();
    assert_eq!(member.outcome, Outcome::Allow, "{member:?}");

    let team_only = engine
        .evaluate(&workers, &store, &message(stranger, BOT))
        .await
        .unwrap();
    assert_eq!(team_only.outcome, Outcome::Deny, "{team_only:?}");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_resource_the_store_does_not_hold_has_no_organization(pool: PgPool) {
    let store = store(pool).await;

    let slice = store.read_slice(&uid(LEE), &uid(GONE)).await.unwrap();

    assert_eq!(slice.org, None);
    assert!(holds(&slice, LEE));
}

/// An organization asking as a bot's owner (ADR-0367) is read as a
/// principal of the slice. One the store holds no row of is no fault:
/// the slice is the resource's, and its organization is read from it.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_organization_principal_with_no_row_reads_the_resources_slice(pool: PgPool) {
    let store = store(pool).await;
    let ghost: Named = ("Iam::Org", "grn:root/iam/org/ghost");

    let slice = store.read_slice(&uid(ghost), &uid(REPO)).await.unwrap();

    assert!(!holds(&slice, ghost), "no row is read as an entity");
    assert_eq!(slice.org, Some(OrgGrn::new(ACME)));
    assert!(holds(&slice, REPO));
    // The decision on it: the organization with no row owns nothing
    // here, and the one the resource names owns it.
    let engine = Engine::load().unwrap();
    let repo = EntityRef {
        entity_type: REPO.0,
        id: REPO.1,
    };
    let owner = |grn: &str| OrgGrn::new(grn);
    let ghost_side = engine
        .evaluate_org_owner(&store, &owner(ghost.1), repo)
        .await
        .unwrap();
    assert_eq!(ghost_side.outcome, Outcome::Deny);
    let acme_side = engine
        .evaluate_org_owner(&store, &owner(ACME), repo)
        .await
        .unwrap();
    assert_eq!(acme_side.outcome, Outcome::Allow);
    // A resource with no row either lies in no organization.
    let gone = store.read_slice(&uid(ghost), &uid(GONE)).await.unwrap();
    assert_eq!(gone.org, None);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_replayed_delivery_changes_nothing(pool: PgPool) {
    let store = store(pool).await;

    let applied = store.apply(&organization()).await.unwrap();

    assert_eq!(
        applied,
        Applied {
            written: 0,
            dropped: organization().len(),
        }
    );
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_earlier_change_arriving_late_is_dropped(pool: PgPool) {
    let store = store(pool).await;
    let left_the_org = [upsert(LEE, 5, None, &[ENG])];
    store.apply(&left_the_org).await.unwrap();

    let late = [upsert(LEE, 3, None, &[MEMBERS, ENG])];
    let applied = store.apply(&late).await.unwrap();

    assert_eq!(
        applied,
        Applied {
            written: 0,
            dropped: 1
        }
    );
    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    let members = uid(MEMBERS);
    assert!(!slice.entities.is_ancestor_of(&members, &uid(LEE)));
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_later_change_replaces_what_an_entity_reaches(pool: PgPool) {
    let store = store(pool).await;

    let moved = [upsert(LEE, 2, None, &[MEMBERS])];
    let applied = store.apply(&moved).await.unwrap();

    assert_eq!(
        applied,
        Applied {
            written: 1,
            dropped: 0
        }
    );
    let slice = store.read_slice(&uid(LEE), &uid(LEE)).await.unwrap();
    assert!(!holds(&slice, ENG), "the team left with the parent");
    assert!(holds(&slice, MEMBERS));
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_deleted_entity_is_gone_and_an_earlier_write_does_not_revive_it(pool: PgPool) {
    let store = store(pool).await;

    store.apply(&[delete(REPO, 4)]).await.unwrap();
    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    assert!(!holds(&slice, REPO));
    assert_eq!(slice.org, None);

    let late = [upsert(REPO, 3, Some(ORG), &[])];
    assert_eq!(store.apply(&late).await.unwrap().dropped, 1);
    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    assert!(!holds(&slice, REPO));

    let recreated = [upsert(REPO, 5, Some(ORG), &[])];
    assert_eq!(store.apply(&recreated).await.unwrap().written, 1);
    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    assert!(holds(&slice, REPO));
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_slice_holds_no_parent_the_store_has_deleted(pool: PgPool) {
    let store = store(pool).await;
    let before = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    assert!(before.entities.is_ancestor_of(&uid(ENG), &uid(LEE)));
    assert!(before.entities.is_ancestor_of(&uid(MEMBERS), &uid(LEE)));

    store.apply(&[delete(ENG, 2)]).await.unwrap();

    let slice = store.read_slice(&uid(LEE), &uid(REPO)).await.unwrap();
    assert!(!slice.entities.is_ancestor_of(&uid(ENG), &uid(LEE)));
    assert!(slice.entities.is_ancestor_of(&uid(MEMBERS), &uid(LEE)));
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_slice_carries_the_operations_an_operator_holds(pool: PgPool) {
    let store = store(pool).await;
    let engine = Engine::load().unwrap();
    let hosting: Named = ("Iam::Operator", "grn:acme/iam/operator/hosting");
    let operator = |sequence: i64, operations: &[&str]| {
        EntityChange::upsert(
            &engine,
            uid(hosting),
            sequence,
            Upsert {
                org: Some(uid(ORG)),
                parents: vec![uid(MEMBERS), uid(ORG)],
                operations: operations.iter().map(ToString::to_string).collect(),
                ..Upsert::default()
            },
        )
        .unwrap()
    };
    let activate = Evaluation {
        subject: EntityRef {
            entity_type: hosting.0,
            id: hosting.1,
        },
        action: "iam:bot.activate",
        resource: EntityRef {
            entity_type: BOT.0,
            id: BOT.1,
        },
        context: json!({}),
    };

    // No link: the operator's operations and the system tier decide.
    let no_links = Workers(&[]);
    store.apply(&[operator(1, &[])]).await.unwrap();
    let none = engine.evaluate(&no_links, &store, &activate).await.unwrap();
    assert_eq!(none.outcome, Outcome::Deny, "{none:?}");

    store
        .apply(&[operator(2, &["iam:bot.activate"])])
        .await
        .unwrap();
    let held = engine.evaluate(&no_links, &store, &activate).await.unwrap();
    assert_eq!(held.outcome, Outcome::Allow, "{held:?}");
}

/// A policy may ask more of who wrote a page than who they are, so what
/// they are in is read with the page, whoever asks.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_page_is_read_with_who_wrote_it_until_it_names_nobody(pool: PgPool) {
    let store = store(pool).await;
    let engine = Engine::load().unwrap();
    let plan: Named = ("Iam::Document", "grn:acme/iam/document/plan");
    let page = |sequence: i64, author: Option<Named>| {
        EntityChange::upsert(
            &engine,
            uid(plan),
            sequence,
            Upsert {
                org: Some(uid(ORG)),
                parents: vec![uid(ORG)],
                author: author.map(uid),
                ..Upsert::default()
            },
        )
        .unwrap()
    };

    store.apply(&[page(1, Some(LEE))]).await.unwrap();
    let slice = store.read_slice(&uid(BOT), &uid(plan)).await.unwrap();
    assert!(slice.entities.is_ancestor_of(&uid(ENG), &uid(LEE)));
    let stored = slice.entities.get(&uid(plan)).unwrap();
    assert!(stored.attr("author").is_some());

    store.apply(&[page(2, None)]).await.unwrap();
    let slice = store.read_slice(&uid(BOT), &uid(plan)).await.unwrap();
    assert!(!holds(&slice, LEE));
    let stored = slice.entities.get(&uid(plan)).unwrap();
    assert!(stored.attr("author").is_none());
}

/// A batch's questions are each decided on what they would read alone:
/// nothing another question named is in the slice of one.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn what_a_batch_holds_answers_each_question_as_a_read_of_its_own(pool: PgPool) {
    let store = store(pool.clone()).await;
    store.apply(&[delete(ENG, 2)]).await.unwrap();
    // The organization names its members, and here they name it: what
    // reaches itself is read once.
    sqlx::query("INSERT INTO entity_references VALUES ($1, $2, $3, $4)")
        .bind(MEMBERS.0)
        .bind(MEMBERS.1)
        .bind(ORG.0)
        .bind(ORG.1)
        .execute(&pool)
        .await
        .unwrap();
    let asked: [(Named, Named, &[Named], Option<Named>); 6] = [
        (LEE, REPO, &[LEE, MEMBERS, ORG, REPO], Some(ORG)),
        (OUTSIDER, REPO, &[OUTSIDER, REPO, ORG, MEMBERS], Some(ORG)),
        (BOT, LEE, &[BOT, ORG, MEMBERS, LEE], None),
        (LEE, GONE, &[LEE, MEMBERS, ORG], None),
        (MEMBERS, REPO, &[MEMBERS, ORG, REPO], Some(ORG)),
        (OUTSIDER, OUTSIDER, &[OUTSIDER], None),
    ];
    let named: Vec<EntityUid> = asked
        .iter()
        .flat_map(|(who, what, ..)| [uid(*who), uid(*what)])
        .collect();

    let held = store.hold(&named).await.unwrap();

    for (who, what, reached, org) in asked {
        let alone = store.read_slice(&uid(who), &uid(what)).await.unwrap();
        let from_held = held.slice(&uid(who), &uid(what)).await.unwrap();
        for slice in [alone, from_held] {
            assert_eq!(
                slice.org,
                org.map(|org| OrgGrn::new(org.1)),
                "{who:?} {what:?}"
            );
            assert_eq!(stored(&slice), names(reached), "{who:?} {what:?}");
        }
    }

    // Asked again, as a batch asks another action of the same pair.
    for (who, what, reached, _) in asked {
        let slice = held.slice(&uid(who), &uid(what)).await.unwrap();
        assert_eq!(stored(&slice), names(reached), "{who:?} {what:?}");
    }

    // One it was not told of is a fault, and not an entity that is not
    // there.
    assert!(held.slice(&uid(LEE), &uid(ORG)).await.is_err());
    assert!(store.hold(&[]).await.is_ok());
}

/// Returns once a session waits for an advisory lock of this database,
/// and fails where none does.
async fn waiting(pool: &PgPool) {
    let seen = async {
        loop {
            let waits: bool = sqlx::query_scalar(
                "SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_database d ON d.oid = l.database
                                WHERE d.datname = current_database()
                                  AND l.locktype = 'advisory' AND NOT l.granted)",
            )
            .fetch_one(pool)
            .await
            .unwrap();
            if waits {
                return;
            }
            tokio::time::sleep(std::time::Duration::from_millis(10)).await;
        }
    };
    tokio::time::timeout(std::time::Duration::from_secs(20), seen)
        .await
        .expect("a session waits for the lock");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_holder_that_goes_quiet_loses_the_lock(pool: PgPool) {
    let mut quiet = pool.begin().await.unwrap();
    entity::hold_orgs(&mut quiet, [&OrgGrn::new(ORG.1)])
        .await
        .unwrap();

    let mut next = pool.begin().await.unwrap();
    let early = entity::hold_orgs(&mut next, [&OrgGrn::new(ORG.1)]).await;
    assert!(early.is_err(), "the holder has the lock for now");
    next.rollback().await.unwrap();

    let taken = async {
        loop {
            let mut next = pool.begin().await.unwrap();
            if entity::hold_orgs(&mut next, [&OrgGrn::new(ORG.1)])
                .await
                .is_ok()
            {
                return;
            }
        }
    };
    tokio::time::timeout(std::time::Duration::from_secs(20), taken)
        .await
        .expect("the lock is free while its holder says nothing");
    assert!(sqlx::query("SELECT 1").execute(&mut *quiet).await.is_err());
}

/// A user names no organization itself. One that joins is of the
/// organization its change names, and one that is deleted of the one
/// its stored entity did.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_change_waits_for_the_lock_of_each_organization_it_is_of(pool: PgPool) {
    const NEW: Named = ("Iam::User", "grn:root/iam/user/new");
    const GLOBEX_MEMBERS: Named = ("Iam::OrgMembers", "grn:root/iam/org/globex");
    let store = store(pool.clone()).await;
    for change in [upsert(NEW, 1, None, &[MEMBERS]), delete(LEE, 2)] {
        let mut held = pool.begin().await.unwrap();
        entity::hold_orgs(&mut held, [&OrgGrn::new(ORG.1)])
            .await
            .unwrap();
        // Another organization's change does not wait.
        store
            .apply(&[upsert(GLOBEX_MEMBERS, 1, None, &[])])
            .await
            .unwrap();

        let applied = tokio::spawn({
            let store = store.clone();
            async move { store.apply(&[change]).await }
        });
        waiting(&pool).await;
        held.commit().await.unwrap();

        assert_eq!(applied.await.unwrap().unwrap().written, 1);
    }
}
