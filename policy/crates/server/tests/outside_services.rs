//! A registered outside service, mvmd's node agent, asking the policy
//! service over AuthZEN's HTTP binding (ADR-0348). The refusals that
//! read no store run anywhere; what is decided runs against Postgres:
//! `make -C policy stack-up suites`.

#![cfg(test)]

mod binding_client;
mod caller_tokens;
mod listening;

use std::str::FromStr;

use binding_client::{Listening, Reply};
use caller_tokens::{Claims, ISSUER, claims, jwks, signer};
use cedar_policy::{EntityId, EntityTypeName, EntityUid};
use decision::{Engine, OrgGrn, Role, RoleScope};
use entity::{EntityChange, EntityStore, Upsert};
use grant::{Body, NewPolicy, PermitRight, PolicyStore};
use listening::{Pair, bound};
use serde_json::{Value, json};
use server::{Registry, Verifier, serve};
use sqlx::PgPool;
use sqlx::migrate::Migrator;
use sqlx::postgres::PgPoolOptions;

static MIGRATIONS: Migrator = sqlx::migrate!("../../migrations");

const CODEHUB: &str = "grn:acme/iam/installation/codehub";
const OTHER_NODE: &str = "mvmd-node-of-globex";
const REGISTERED: &str = r#"[
  {"sub": "mvmd-node", "service": "sandbox", "org": "acme", "namespaces": ["acme-ns", "acme-dev"]},
  {"sub": "mvmd-node-of-globex", "service": "sandbox", "org": "globex", "namespaces": ["globex-ns"]}
]"#;
const ACME: &str = "grn:root/iam/org/acme";
const EVALUATION: &str = "/access/v1/evaluation";
const EVALUATIONS: &str = "/access/v1/evaluations";
const CHANGES: &str = "/garam/policy/v1/entity-changes";

fn unreachable_pool() -> PgPool {
    PgPoolOptions::new()
        .acquire_timeout(std::time::Duration::from_millis(300))
        .connect_lazy("postgres://nobody@127.0.0.1:1/none")
        .unwrap()
}

async fn serving(pool: PgPool) -> Listening {
    let pair = Pair::new();
    let bound = bound().await;
    let verifier = Verifier::from_jwks(&jwks(&[signer()]), ISSUER)
        .unwrap()
        .with_outside(Registry::from_json(REGISTERED.as_bytes()).unwrap());
    tokio::spawn(serve(
        pool,
        verifier,
        pair.identity(),
        bound.listeners,
        std::future::pending(),
    ));
    Listening {
        cert: pair.cert,
        address: bound.contract,
    }
}

fn token(sub: &str) -> String {
    signer().sign(&Claims {
        sub: sub.to_owned(),
        ..claims()
    })
}

/// A question as mvmd's node agent words it (mvmd ADR 0125): its own
/// names for the types and the action, and nothing of garam's.
fn question(caller: &str, action: &str, sandbox: &str) -> Value {
    json!({
        "subject": {"type": "caller", "id": caller,
                    "properties": {"source": "oidc", "groups": ["ops"]}},
        "action": {"name": action},
        "resource": {"type": "sandbox", "id": sandbox,
                     "properties": {"namespace": "acme-ns", "labels": {"a": "b"}}},
        "context": {"request_id": "r-1", "node": "node-7"},
    })
}

async fn ask(service: &Listening, sub: &str, path: &str, body: &Value) -> Reply {
    service
        .call("POST", path, Some(&token(sub)), &[], Some(body))
        .await
}

#[tokio::test]
async fn an_unregistered_service_and_a_call_without_credentials_are_refused() {
    let service = serving(unreachable_pool()).await;
    let body = question("c1", "sandbox.wake", "acme-ns/box");

    let none = service
        .call("POST", EVALUATION, None, &[], Some(&body))
        .await;
    assert_eq!(none.status, 401, "{}", none.body);
    // A token that verifies and names no registered service is refused
    // as every unknown service is.
    for sub in [
        "mvmd-unregistered",
        "mvmd-Node",
        "grn:acme/iam/installation/mvmd",
    ] {
        let reply = ask(&service, sub, EVALUATION, &body).await;
        assert_eq!(reply.status, 403, "{sub}: {}", reply.body);
    }
    // A token another issuer signed is no credential either.
    let forged = signer().sign(&Claims {
        iss: "https://elsewhere.test".to_owned(),
        sub: "mvmd-node".to_owned(),
        ..claims()
    });
    let reply = service
        .call("POST", EVALUATION, Some(&forged), &[], Some(&body))
        .await;
    assert_eq!(reply.status, 401, "{}", reply.body);
}

#[tokio::test]
async fn a_resource_of_another_organization_is_refused_before_any_store_is_read() {
    let service = serving(unreachable_pool()).await;
    // acme's service names a globex namespace, a bare name, a deeper
    // path and another service's action.
    for sandbox in ["globex-ns/box", "box", "acme-ns/a/b", "acme-ns/"] {
        let body = question("c1", "sandbox.wake", sandbox);
        let reply = ask(&service, "mvmd-node", EVALUATION, &body).await;
        assert_eq!(reply.status, 403, "{sandbox}: {}", reply.body);
    }
    let codehub = question("c1", "codehub:repo.read", "acme-ns/box");
    let reply = ask(&service, "mvmd-node", EVALUATION, &codehub).await;
    assert_eq!(reply.status, 403, "{}", reply.body);
    // The same namespace is the other organization's own to ask about.
    let own = question("c1", "sandbox.wake", "globex-ns/box");
    let reply = ask(&service, OTHER_NODE, EVALUATION, &own).await;
    assert_ne!(reply.status, 403, "{}", reply.body);
    // A batch is refused as a whole by the same rule.
    let batch = json!({"subject": {"type": "caller", "id": "c1"},
        "action": {"name": "sandbox.wake"},
        "evaluations": [{"resource": {"type": "sandbox", "id": "globex-ns/box"}}]});
    let reply = ask(&service, "mvmd-node", EVALUATIONS, &batch).await;
    assert_eq!(reply.status, 403, "{}", reply.body);
}

/// The actor is `context.actor` alone, in the spec's form, built from
/// the outermost `act` only (sandbox-capabilities 1.0.0-rc.5): an
/// action's property named `actor`, and an actor carrying a nested
/// `act`, are refused before any store is read.
#[tokio::test]
async fn an_actor_anywhere_but_the_context_or_with_a_nested_act_is_refused() {
    let service = serving(unreachable_pool()).await;
    let helper = json!({"type": "bot", "id": "grn:acme/iam/bot/helper",
                        "properties": {"iss": ISSUER}});
    let with_actor = |actor: Value| {
        let mut body = question("c1", "sandbox.wake", "acme-ns/box");
        body["context"]["actor"] = actor;
        body
    };

    let mut in_action = question("c1", "sandbox.wake", "acme-ns/box");
    in_action["action"]["properties"] = json!({"actor": helper});
    let mut nested_in_properties = helper.clone();
    nested_in_properties["properties"]["act"] = json!({"sub": "grn:acme/iam/bot/other"});
    let mut nested_beside = helper.clone();
    nested_beside["act"] = json!({"sub": "grn:acme/iam/bot/other"});
    for (case, body) in [
        ("action.properties.actor", in_action),
        (
            "a nested act in properties",
            with_actor(nested_in_properties),
        ),
        ("a nested act beside the actor", with_actor(nested_beside)),
    ] {
        let reply = ask(&service, "mvmd-node", EVALUATION, &body).await;
        assert_eq!(reply.status, 400, "{case}: {}", reply.body);
    }

    // The control: the spec's own form is past every check, and
    // reaches the store that is out of reach.
    let reply = ask(&service, "mvmd-node", EVALUATION, &with_actor(helper)).await;
    assert_eq!(reply.status, 503, "{}", reply.body);
}

#[tokio::test]
async fn an_outside_service_writes_no_entity() {
    let service = serving(unreachable_pool()).await;
    let body = json!({"changes": [{
        "entity": {"type": "Iam::Org", "id": ACME},
        "sequence": "1",
        "upsert": {},
    }]});
    let reply = ask(&service, "mvmd-node", CHANGES, &body).await;
    assert_eq!(reply.status, 403, "{}", reply.body);
}

#[test]
fn a_registration_naming_the_closed_list_or_a_shared_namespace_does_not_load() {
    let refused = |raw: &str| Registry::from_json(raw.as_bytes()).is_err();
    assert!(refused(
        r#"[{"sub":"platform","service":"sandbox","org":"acme","namespaces":["n"]}]"#
    ));
    assert!(refused(&format!(
        r#"[{{"sub":"{CODEHUB}","service":"sandbox","org":"acme","namespaces":["n"]}}]"#
    )));
    assert!(refused(
        r#"[{"sub":"a","service":"iam","org":"acme","namespaces":["n"]}]"#
    ));
    assert!(refused(
        r#"[{"sub":"a","service":"codehub","org":"acme","namespaces":["n"]}]"#
    ));
    assert!(refused(
        r#"[{"sub":"a","service":"sandbox","org":"root","namespaces":["n"]}]"#
    ));
    assert!(refused(
        r#"[{"sub":"a","service":"sandbox","org":"acme","namespaces":[]}]"#
    ));
    assert!(refused(
        r#"[{"sub":"a","service":"sandbox","org":"acme","namespaces":["n"]},
            {"sub":"b","service":"sandbox","org":"globex","namespaces":["n"]}]"#
    ));
    assert!(refused(
        r#"[{"sub":"a","service":"sandbox","org":"acme","namespaces":["n"],"x":1}]"#
    ));
    assert!(Registry::from_json(REGISTERED.as_bytes()).is_ok());
}

fn uid(kind: &str, id: &str) -> EntityUid {
    EntityUid::from_type_name_and_id(EntityTypeName::from_str(kind).unwrap(), EntityId::new(id))
}

/// The organization allows a caller by a `permit` its owner wrote,
/// naming the caller's GRN as it does a user.
async fn seed(pool: &PgPool) {
    let engine = Engine::load().unwrap();
    let owner = uid("Iam::User", "grn:acme/iam/user/owen");
    let changes = [
        EntityChange::upsert(&engine, uid("Iam::OrgMembers", ACME), 1, Upsert::default()).unwrap(),
        EntityChange::upsert(
            &engine,
            uid("Iam::Org", ACME),
            1,
            Upsert {
                org: Some(uid("Iam::Org", ACME)),
                members: Some(uid("Iam::OrgMembers", ACME)),
                ..Upsert::default()
            },
        )
        .unwrap(),
        EntityChange::upsert(
            &engine,
            owner.clone(),
            1,
            Upsert {
                parents: vec![uid("Iam::OrgMembers", ACME)],
                ..Upsert::default()
            },
        )
        .unwrap(),
    ];
    let entities = EntityStore::new(pool.clone(), engine.clone());
    entities.apply(&changes).await.unwrap();
    let org = OrgGrn::new(ACME);
    let store = PolicyStore::new(pool.clone());
    let owning = Body::role_link(
        &engine,
        &org,
        Role::Owner,
        RoleScope::Organization,
        owner,
        uid("Iam::Org", ACME),
    )
    .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .create(NewPolicy {
            grn: "grn:acme/iam/policy/owen",
            name: "seeded",
            body: owning,
            created_by: "test",
        })
        .await
        .unwrap();
    store
        .begin(&org)
        .await
        .unwrap()
        .activate("grn:acme/iam/policy/owen")
        .await
        .unwrap();
    let right = PermitRight::ask(
        &engine,
        &store,
        &entities,
        &org,
        decision::EntityRef {
            entity_type: "Iam::User",
            id: "grn:acme/iam/user/owen",
        },
    )
    .await
    .unwrap();
    let allows = |caller: &str, actions: &[&str]| {
        let actions: Vec<String> = actions
            .iter()
            .map(|action| format!(r#"Sandbox::Action::"{action}""#))
            .collect();
        format!(
            r#"permit (principal == Sandbox::Caller::"grn:acme/sandbox/caller/{caller}", action in [{}], resource in Iam::Org::"{ACME}");"#,
            actions.join(", ")
        )
    };
    for (caller, actions, grn) in [
        (
            "admin-caller",
            &[
                "sandbox.wake",
                "sandbox.exec",
                "sandbox.file-read",
                "sandbox.port-expose",
                "sandbox.port-list",
            ][..],
            "grn:acme/iam/policy/node-admin",
        ),
        (
            "member-caller",
            &["sandbox.port-list"][..],
            "grn:acme/iam/policy/node-member",
        ),
    ] {
        let body = Body::permit(&engine, &right, &allows(caller, actions)).unwrap();
        store
            .begin(&org)
            .await
            .unwrap()
            .create(NewPolicy {
                grn,
                name: "seeded",
                body,
                created_by: "grn:acme/iam/user/owen",
            })
            .await
            .unwrap();
        store
            .begin(&org)
            .await
            .unwrap()
            .activate_permit(grn, &right)
            .await
            .unwrap();
    }
}

async fn decided(service: &Listening, body: &Value) -> bool {
    let reply = ask(service, "mvmd-node", EVALUATION, body).await;
    assert_eq!(reply.status, 200, "{}", reply.body);
    reply.json()["decision"].as_bool().unwrap()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_sandbox_action_is_allowed_to_a_caller_its_organization_holds_and_denied_to_others(
    pool: PgPool,
) {
    seed(&pool).await;
    let service = serving(pool).await;

    let wake = |who: &str| question(who, "sandbox.wake", "acme-ns/box");
    assert!(decided(&service, &wake("admin-caller")).await);
    assert!(!decided(&service, &wake("member-caller")).await);
    assert!(!decided(&service, &wake("stranger")).await);
    let list = |who: &str| question(who, "sandbox.port.list", "acme-dev/box");
    assert!(decided(&service, &list("member-caller")).await);
    assert!(!decided(&service, &list("stranger")).await);

    // A file action's path rides the action's properties, a port its own.
    let mut read = wake("admin-caller");
    read["action"] = json!({"name": "sandbox.file.read", "properties": {"path": "/etc/hosts"}});
    assert!(decided(&service, &read).await);
    let mut expose = wake("admin-caller");
    expose["action"] = json!({"name": "sandbox.port.expose", "properties": {"port": 8080}});
    assert!(decided(&service, &expose).await);

    // The batch answers each entry, in the order it was asked.
    let batch = json!({
        "subject": {"type": "caller", "id": "admin-caller"},
        "action": {"name": "sandbox.exec"},
        "evaluations": [
            {"resource": {"type": "sandbox", "id": "acme-ns/one"}},
            {"subject": {"type": "caller", "id": "stranger"},
             "resource": {"type": "sandbox", "id": "acme-ns/two"}},
        ],
    });
    let reply = ask(&service, "mvmd-node", EVALUATIONS, &batch).await;
    assert_eq!(reply.status, 200, "{}", reply.body);
    let answers: Vec<bool> = reply.json()["evaluations"]
        .as_array()
        .unwrap()
        .iter()
        .map(|entry| entry["decision"].as_bool().unwrap())
        .collect();
    assert_eq!(answers, [true, false]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_caller_held_by_one_organization_is_denied_the_resources_of_a_namespace_it_shares_with_none(
    pool: PgPool,
) {
    seed(&pool).await;
    let service = serving(pool).await;
    // globex's service names admin-caller, whom only acme holds: the
    // organization is the registration's, so acme's link reaches nothing.
    let body = question("admin-caller", "sandbox.wake", "globex-ns/box");
    let reply = ask(&service, OTHER_NODE, EVALUATION, &body).await;
    assert_eq!(reply.status, 200, "{}", reply.body);
    assert_eq!(reply.json()["decision"], json!(false));
}
