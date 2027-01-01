//! The store against Postgres: `make -C policy stack-up suites`.

#![cfg(test)]

use std::str::FromStr;

use cedar_policy::{EntityId, EntityTypeName, EntityUid, PolicyId};
use decision::{Engine, OrgGrn, OrgPolicies, PolicySource, Role, RoleLink, RoleScope};
use grant::{Body, Error, NewPolicy, PolicyStore};
use sqlx::PgPool;

const ACME: &str = "grn:root/iam/org/acme";
const GLOBEX: &str = "grn:root/iam/org/globex";
const GRANT: &str = "grn:acme/iam/policy/lee-member";

fn uid(entity_type: &str, id: &str) -> EntityUid {
    EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(entity_type).unwrap(),
        EntityId::new(id),
    )
}

fn role(role: Role) -> Body {
    Body::role_link(
        &Engine::load().unwrap(),
        &OrgGrn::new(ACME),
        role,
        RoleScope::Organization,
        uid("Iam::User", "grn:acme/iam/user/lee"),
        uid("Iam::Org", ACME),
    )
    .unwrap()
}

fn draft(body: Body) -> NewPolicy<'static> {
    NewPolicy {
        grn: GRANT,
        name: "lee",
        body,
        created_by: "grn:acme/iam/user/kim",
    }
}

async fn active(store: &PolicyStore, org: &OrgGrn) -> OrgPolicies {
    store.active(org).await.unwrap()
}

fn roles(policies: &OrgPolicies) -> Vec<Role> {
    policies
        .links
        .iter()
        .map(|link: &RoleLink| link.role)
        .collect()
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_draft_decides_nothing_until_it_is_activated(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);

    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    assert!(active(&store, &org).await.links.is_empty());

    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    assert_eq!(roles(&active(&store, &org).await), [Role::Member]);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_is_read_and_written_only_by_its_own_organization(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    let other = OrgGrn::new(GLOBEX);
    let kim = "grn:acme/iam/user/kim";
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();

    assert!(active(&store, &other).await.links.is_empty());
    let admin = role(Role::Admin);
    let rewrite = store
        .begin(&other)
        .await
        .unwrap()
        .append_version(GRANT, &admin, kim);
    assert!(matches!(rewrite.await, Err(Error::ForeignPolicy(_))));
    let moved = store.begin(&other).await.unwrap().roll_back(GRANT, 1).await;
    assert!(matches!(moved, Err(Error::ForeignPolicy(_))), "{moved:?}");
    let activated = store.begin(&other).await.unwrap().activate(GRANT).await;
    assert!(matches!(activated, Err(Error::ForeignPolicy(_))));
    let deleted = store.begin(&other).await.unwrap().delete(GRANT).await;
    assert!(matches!(deleted, Err(Error::ForeignPolicy(_))));
    let read = store.versions(&other, GRANT).await;
    assert!(matches!(read, Err(Error::ForeignPolicy(_))), "{read:?}");

    assert_eq!(roles(&active(&store, &org).await), [Role::Member]);
    assert_eq!(store.versions(&org, GRANT).await.unwrap().len(), 1);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_is_created_only_under_its_own_organizations_grn(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    let named = |grn| NewPolicy {
        grn,
        ..draft(role(Role::Member))
    };

    for grn in [
        "grn:globex/iam/policy/squatted",
        "tenant-isolation",
        "role-org-owner",
        "grn:acme/iam/group/eng",
        "grn:acme/iam/policy/",
    ] {
        let refused = store.begin(&org).await.unwrap().create(named(grn)).await;
        assert!(
            matches!(refused, Err(Error::ForeignPolicy(_))),
            "{grn}: {refused:?}"
        );
    }

    store
        .begin(&org)
        .await
        .unwrap()
        .create(named(GRANT))
        .await
        .unwrap();
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_cannot_point_at_a_version_it_does_not_hold(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let dangling = sqlx::query("UPDATE policies SET default_version = 99")
        .execute(&pool)
        .await;
    assert!(dangling.is_err(), "{dangling:?}");

    let control = sqlx::query("UPDATE policies SET default_version = 1")
        .execute(&pool)
        .await;
    assert!(control.is_ok(), "{control:?}");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_stored_guardrail_past_the_bounds_fails_the_read_and_does_not_parse(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    let engine = Engine::load().unwrap();
    let body = Body::guardrail(&engine, &org, "forbid (principal, action, resource);").unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(body))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    let nested = format!("{}true{}", "(".repeat(200), ")".repeat(200));
    let source = format!("forbid (principal, action, resource) when {{ {nested} }};");
    sqlx::query(
        "INSERT INTO policy_versions (policy_grn, version, body, created_by)
         VALUES ($1, 2, jsonb_build_object('kind', 'guardrail', 'source', $2::text), 'test')",
    )
    .bind(GRANT)
    .bind(source)
    .execute(&pool)
    .await
    .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 2)
        .await
        .unwrap();

    let read = store.active_policies(&org).await;

    assert!(matches!(read, Err(Error::GuardrailTooDeep)), "{read:?}");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn appending_a_version_leaves_the_default_where_it_is(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();

    let version = store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &role(Role::Admin), "grn:acme/iam/user/kim")
        .await
        .unwrap();

    assert_eq!(version, 2);
    assert_eq!(roles(&active(&store, &org).await), [Role::Member]);
    assert_eq!(store.versions(&org, GRANT).await.unwrap().len(), 2);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_default_moves_to_any_stored_version_and_no_other(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    let kim = "grn:acme/iam/user/kim";
    store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &role(Role::Admin), kim)
        .await
        .unwrap();

    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 2)
        .await
        .unwrap();
    assert_eq!(roles(&active(&store, &org).await), [Role::Admin]);
    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 1)
        .await
        .unwrap();
    assert_eq!(roles(&active(&store, &org).await), [Role::Member]);

    let refused = store.begin(&org).await.unwrap().roll_back(GRANT, 3).await;
    assert!(
        matches!(refused, Err(Error::NoSuchVersion { version: 3, .. })),
        "{refused:?}"
    );
    assert_eq!(roles(&active(&store, &org).await), [Role::Member]);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_stored_version_cannot_be_rewritten_or_removed(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let rewritten = sqlx::query("UPDATE policy_versions SET created_by = 'someone'")
        .execute(&pool)
        .await;
    assert!(rewritten.is_err(), "{rewritten:?}");
    let removed = sqlx::query("DELETE FROM policy_versions")
        .execute(&pool)
        .await;
    assert!(removed.is_err(), "{removed:?}");

    let versions = store.versions(&org, GRANT).await.unwrap();
    assert_eq!(versions.len(), 1);
    assert_eq!(versions[0].created_by, "grn:acme/iam/user/kim");
    assert!(versions[0].created_at > 0, "{}", versions[0].created_at);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn deleting_a_policy_takes_its_versions_with_it(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();

    store
        .begin(&org)
        .await
        .unwrap()
        .delete(GRANT)
        .await
        .unwrap();

    assert!(store.versions(&org, GRANT).await.unwrap().is_empty());
    assert!(active(&store, &org).await.links.is_empty());
    let again = store.begin(&org).await.unwrap().delete(GRANT).await;
    assert!(matches!(again, Err(Error::NotFound(_))), "{again:?}");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_grn_is_held_by_one_policy(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let again = store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Admin)))
        .await;
    assert!(matches!(again, Err(Error::AlreadyExists(_))), "{again:?}");
    assert_eq!(store.versions(&org, GRANT).await.unwrap().len(), 1);
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_guardrail_reads_back_as_a_forbid_under_its_grn(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    let engine = Engine::load().unwrap();
    let body = Body::guardrail(&engine, &org, "forbid (principal, action, resource);").unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(body))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();

    let policies = active(&store, &org).await;

    assert_eq!(policies.guardrails.len(), 1);
    assert_eq!(policies.guardrails[0].id().to_string(), GRANT);
    assert!(
        engine
            .compose(&policies.links, &policies.guardrails)
            .is_ok()
    );
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_policy_is_read_and_listed_by_its_own_organization(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let one = store.get(&org, GRANT).await.unwrap();
    let all = store.list(&org).await.unwrap();
    let other = store.list(&OrgGrn::new(GLOBEX)).await.unwrap();

    assert_eq!(one.grn, GRANT);
    assert_eq!(all.len(), 1);
    assert!(other.is_empty());
    let missing = store.get(&org, "grn:acme/iam/policy/none").await;
    assert!(matches!(missing, Err(Error::NotFound(_))), "{missing:?}");
    let foreign = store.get(&OrgGrn::new(GLOBEX), GRANT).await;
    assert!(foreign.is_err(), "{foreign:?}");
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_version_of_another_kind_is_refused_by_the_store(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    let guardrail = Body::guardrail(
        &Engine::load().unwrap(),
        &org,
        "forbid (principal, action, resource);",
    )
    .unwrap();

    let appended = store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &guardrail, "grn:acme/iam/user/kim")
        .await;

    assert!(
        matches!(appended, Err(Error::KindChange(_))),
        "{appended:?}"
    );
}

/// The second write reads what the first one stored: it is decided from
/// nothing older (ADR-0473 decision 6).
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_of_an_organization_waits_for_the_one_before_it(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();

    let mut first = store.begin(&org).await.unwrap();
    assert_eq!(first.get(GRANT).await.unwrap().default_version, 1);
    let second = tokio::spawn({
        let (store, org) = (store.clone(), org.clone());
        async move {
            let mut write = store.begin(&org).await.unwrap();
            write.versions(GRANT).await.unwrap().len()
        }
    });
    waiting(&pool).await;
    first
        .append_version(GRANT, &role(Role::Admin), "grn:acme/iam/user/kim")
        .await
        .unwrap();

    assert_eq!(second.await.unwrap(), 2);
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

/// A version stored before the actions were divided that names a part
/// was written knowing the division: it is read as one stored since.
/// One that also names an old name where its parts cannot be read is
/// asked both ways, and refuses nobody else's questions.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_version_stored_before_that_names_a_part_is_asked_by_it(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(forbid(&org, "org.member-remove")))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    // Version `version` as a release that does not name the column
    // writes it, made the one that decides.
    let stored_before = async |version: i32, source: &str| {
        sqlx::query(
            "INSERT INTO policy_versions (policy_grn, version, body, created_by)
             SELECT policy_grn, $1, jsonb_set(body, '{source}', to_jsonb($2::text)), created_by
             FROM policy_versions WHERE version = 1",
        )
        .bind(version)
        .bind(source)
        .execute(&pool)
        .await
        .unwrap();
        store
            .begin(&org)
            .await
            .unwrap()
            .roll_back(GRANT, version)
            .await
            .unwrap();
        active(&store, &org).await
    };
    let only = [PolicyId::new(GRANT)].into();

    let part = r#"forbid (principal, action == Iam::Action::"org.member-remove", resource);"#;
    let read = stored_before(2, part).await;
    assert!(read.earlier.is_empty() && read.both.is_empty(), "{read:?}");

    let grouped = r#"forbid (principal, action, resource) when {
        action == Iam::Action::"org.invite" || action == Iam::Action::"org.member-remove" };"#;
    let read = stored_before(3, grouped).await;
    assert!(read.earlier.is_empty() && read.both.is_empty(), "{read:?}");
    let text = texts(&read).concat();
    assert!(
        text.contains(r#"action in Iam::Action::"org.invite""#),
        "{text}"
    );

    let odd = r#"forbid (principal, action, resource) when {
        (action) == Iam::Action::"org.invite" || action == Iam::Action::"org.member-remove" };"#;
    let read = stored_before(4, odd).await;
    assert_eq!(read.earlier, only);
    assert_eq!(read.both, only);
    assert_eq!(read.guardrails.len(), 1);
}

fn forbid(org: &OrgGrn, action: &str) -> Body {
    let source = format!(r#"forbid (principal, action == Iam::Action::"{action}", resource);"#);
    Body::guardrail(&Engine::load().unwrap(), org, &source).unwrap()
}

fn texts(policies: &OrgPolicies) -> Vec<String> {
    policies
        .guardrails
        .iter()
        .map(|guardrail| format!("{} {guardrail}", guardrail.id()))
        .collect()
}

/// One store keeps what it parsed (ADR-0463), and the next read answers
/// what the rows hold all the same.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_is_answered_by_the_next_read_of_a_store_that_has_parsed(pool: PgPool) {
    let store = PolicyStore::new(pool);
    let org = OrgGrn::new(ACME);
    let kim = "grn:acme/iam/user/kim";
    let only = |action: &str| {
        vec![format!(
            "{GRANT} forbid(\n  principal,\n  action == Iam::Action::\"{action}\",\n  resource\n);"
        )]
    };
    let squeezed = |texts: Vec<String>| -> Vec<String> {
        texts
            .into_iter()
            .map(|text| text.split_whitespace().collect())
            .collect()
    };
    let read = || async { squeezed(texts(&active(&store, &org).await)) };
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(forbid(&org, "org.delete")))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    assert_eq!(read().await, squeezed(only("org.delete")));

    let changed = forbid(&org, "org.member-list");
    store
        .begin(&org)
        .await
        .unwrap()
        .append_version(GRANT, &changed, kim)
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 2)
        .await
        .unwrap();
    assert_eq!(read().await, squeezed(only("org.member-list")));

    store
        .begin(&org)
        .await
        .unwrap()
        .deactivate(GRANT)
        .await
        .unwrap();
    assert!(read().await.is_empty());

    store
        .begin(&org)
        .await
        .unwrap()
        .delete(GRANT)
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(forbid(&org, "bot.read")))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    assert_eq!(read().await, squeezed(only("bot.read")));

    let other = OrgGrn::new(GLOBEX);
    let theirs = "grn:globex/iam/policy/lee-member";
    let copy = NewPolicy {
        grn: theirs,
        ..draft(forbid(&other, "bot.read"))
    };
    store
        .begin(&other)
        .await
        .unwrap()
        .create(copy)
        .await
        .unwrap();
    store
        .begin(&other)
        .await
        .unwrap()
        .activate(theirs)
        .await
        .unwrap();
    let read_of_theirs = texts(&active(&store, &other).await);
    assert!(
        read_of_theirs.len() == 1 && read_of_theirs[0].starts_with(theirs),
        "{read_of_theirs:?}"
    );
}

/// ADR-0473 decision 18. A row written without the column, as a release
/// that does not name it writes one, is read as stored before the
/// actions were divided, and one the store writes is not. A rollback
/// keeps what its version was stored as.
#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_version_is_read_as_the_release_that_stored_it_wrote_it(pool: PgPool) {
    let store = PolicyStore::new(pool.clone());
    let org = OrgGrn::new(ACME);
    store
        .begin(&org)
        .await
        .unwrap()
        .create(draft(role(Role::Member)))
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate(GRANT)
        .await
        .unwrap();
    assert!(active(&store, &org).await.earlier.is_empty());

    sqlx::query(
        "INSERT INTO policy_versions (policy_grn, version, body, created_by)
         SELECT policy_grn, 2, body, created_by FROM policy_versions WHERE version = 1",
    )
    .execute(&pool)
    .await
    .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 2)
        .await
        .unwrap();
    let earlier = active(&store, &org).await.earlier;
    assert_eq!(earlier, [PolicyId::new(GRANT)].into());

    store
        .begin(&org)
        .await
        .unwrap()
        .roll_back(GRANT, 1)
        .await
        .unwrap();
    assert!(active(&store, &org).await.earlier.is_empty());
}
