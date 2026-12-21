//! A question a bot asks for its owner, with `actor` naming the bot
//! (ADR-0362 decision 6, ADR-0367), over a real gRPC connection with
//! the stores held in memory: this suite reads no database.

#![cfg(test)]

mod caller_tokens;

use std::collections::BTreeMap;
use std::str::FromStr;

use caller_tokens::{Claims, ISSUER, claims, jwks, signer};
use cedar_policy::{EntityId, EntityTypeName, EntityUid, EvalResult, Policy, PolicyId};
use decision::{
    Cause, Engine, EntitySlice, EntitySource, OrgGrn, OrgPolicies, PolicySource, Role, RoleLink,
    RoleScope,
};
use entity::{Applied, EntityChange, Error};
use serde_json::json;
use server::proto::policy_service_client::PolicyServiceClient;
use server::proto::{
    Action, Actor, EvaluateRequest, EvaluateResponse, Evaluation, EvaluationsRequest, Resource,
    Subject,
};
use server::{EntitySink, Registration, Registry, Service, Verifier, authenticated};
use tokio::net::TcpListener;
use tokio_stream::wrappers::TcpListenerStream;
use tonic::transport::{Channel, Server};
use tonic::{Code, Request, Status};

type Named = (&'static str, &'static str);

const ACME: &str = "grn:root/iam/org/acme";
const GLOBEX: &str = "grn:root/iam/org/globex";
const ACME_ORG: Named = ("Iam::Org", ACME);
const GLOBEX_ORG: Named = ("Iam::Org", GLOBEX);
/// A member of acme holding the member role.
const LEE: Named = ("Iam::User", "grn:acme/iam/user/lee");
/// A member of acme holding no role.
const MIA: Named = ("Iam::User", "grn:acme/iam/user/mia");
/// Acme's bot, holding the worker role.
const HELPER: &str = "grn:acme/iam/bot/helper";
/// Acme's bot, holding no role.
const IDLE: &str = "grn:acme/iam/bot/idle";
/// Globex's bot, holding the worker role in globex.
const RIVAL: &str = "grn:globex/iam/bot/rival";
/// What the member and the worker role both hold.
const READ: &str = "iam:document.read";
const OUTSIDE: &str =
    r#"{"sub": "mvmd-node", "service": "sandbox", "org": "acme", "namespaces": ["acme-ns"]}"#;
const WAKE: &str = "sandbox:sandbox.wake";
const BOX: Named = ("Sandbox::Sandbox", "acme-ns/box");

fn uid(named: Named) -> EntityUid {
    EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(named.0).unwrap(),
        EntityId::new(named.1),
    )
}

fn link(id: &str, role: Role, principal: Named, org: Named) -> RoleLink {
    RoleLink {
        id: PolicyId::new(id),
        role,
        scope: RoleScope::Organization,
        principal: uid(principal),
        resource: uid(org),
    }
}

fn registration() -> Registration {
    serde_json::from_str(OUTSIDE).unwrap()
}

/// What acme permits its node's callers: lee and the helper bot may
/// wake its Sandboxes, each named as the registration names a caller.
fn sandbox_permits() -> Vec<Policy> {
    let registration = registration();
    [LEE.1, HELPER, ACME]
        .iter()
        .enumerate()
        .map(|(index, name)| {
            let text = format!(
                r#"permit (principal == Sandbox::Caller::"{}", action == Sandbox::Action::"sandbox.wake", resource in Iam::Org::"{ACME}");"#,
                registration.caller_grn(name)
            );
            Policy::parse(Some(PolicyId::new(format!("wake-{index}"))), text).unwrap()
        })
        .collect()
}

/// Two organizations held in memory: what the store would answer.
struct Memory {
    engine: Engine,
    policies: BTreeMap<String, OrgPolicies>,
}

impl Memory {
    fn new() -> Self {
        let engine = Engine::load().unwrap();
        let acme = OrgPolicies {
            links: vec![
                link("lee-member", Role::Member, LEE, ACME_ORG),
                link(
                    "helper-worker",
                    Role::Worker,
                    ("Iam::Bot", HELPER),
                    ACME_ORG,
                ),
            ],
            guardrails: Vec::new(),
            permits: sandbox_permits(),
        };
        let globex = OrgPolicies {
            links: vec![link(
                "rival-worker",
                Role::Worker,
                ("Iam::Bot", RIVAL),
                GLOBEX_ORG,
            )],
            ..OrgPolicies::default()
        };
        Self {
            engine,
            policies: BTreeMap::from([(ACME.to_owned(), acme), (GLOBEX.to_owned(), globex)]),
        }
    }

    fn directory(&self) -> cedar_policy::Entities {
        let org = |grn: &str| json!({"__entity": {"type": "Iam::Org", "id": grn}});
        let members = |grn: &str| json!({"type": "Iam::OrgMembers", "id": grn});
        let in_org = |grn: &str| json!({"type": "Iam::Org", "id": grn});
        let mut list = Vec::new();
        for grn in [ACME, GLOBEX] {
            list.push(json!({"uid": members(grn), "attrs": {}, "parents": []}));
            list.push(json!({
                "uid": in_org(grn),
                "attrs": {"org": org(grn), "members": {"__entity": members(grn)}},
                "parents": [],
            }));
        }
        for user in [LEE.1, MIA.1] {
            list.push(json!({
                "uid": {"type": "Iam::User", "id": user},
                "attrs": {},
                "parents": [members(ACME)],
            }));
        }
        for (bot, home) in [(HELPER, ACME), (IDLE, ACME), (RIVAL, GLOBEX)] {
            list.push(json!({
                "uid": {"type": "Iam::Bot", "id": bot},
                "attrs": {"org": org(home)},
                "parents": [members(home), in_org(home)],
            }));
        }
        self.engine.entities(json!(list)).unwrap()
    }
}

impl PolicySource for Memory {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        Ok(self.policies.get(org.as_str()).cloned().unwrap_or_default())
    }
}

impl EntitySource for Memory {
    async fn slice(&self, _: &EntityUid, resource: &EntityUid) -> Result<EntitySlice, Cause> {
        let entities = self.directory();
        let org = entities
            .get(resource)
            .and_then(|entity| entity.attr("org"))
            .and_then(Result::ok)
            .and_then(|value| match value {
                EvalResult::EntityUid(org) => Some(OrgGrn::new(org.id().unescaped())),
                _ => None,
            });
        Ok(EntitySlice { entities, org })
    }
}

impl EntitySink for Memory {
    async fn apply(&self, _: &[EntityChange]) -> Result<Applied, Error> {
        Ok(Applied {
            written: 0,
            dropped: 0,
        })
    }
}

async fn client() -> PolicyServiceClient<Channel> {
    let service =
        Service::new(Memory::new().engine, Memory::new(), Memory::new()).trusting_actors_of(ISSUER);
    let verifier = Verifier::from_jwks(&jwks(&[signer()]), ISSUER)
        .unwrap()
        .with_outside(Registry::from_json(format!("[{OUTSIDE}]").as_bytes()).unwrap());
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    tokio::spawn(
        Server::builder()
            .add_service(authenticated(service, verifier))
            .serve_with_incoming(TcpListenerStream::new(listener)),
    );
    let channel = Channel::from_shared(format!("http://{address}"))
        .unwrap()
        .connect()
        .await
        .unwrap();
    PolicyServiceClient::new(channel)
}

fn bot(id: &str) -> Actor {
    Actor {
        r#type: "bot".into(),
        id: id.into(),
        iss: ISSUER.into(),
    }
}

fn question(who: Named, action: &str, what: Named, actor: Option<Actor>) -> EvaluateRequest {
    EvaluateRequest {
        subject: Some(Subject {
            r#type: who.0.into(),
            id: who.1.into(),
        }),
        action: Some(Action {
            name: action.into(),
        }),
        resource: Some(Resource {
            r#type: what.0.into(),
            id: what.1.into(),
            properties: None,
        }),
        context: None,
        read: 0,
        probe: false,
        without_permits: false,
        actor,
    }
}

fn as_caller<T>(sub: &str, message: T) -> Request<T> {
    let token = signer().sign(&Claims {
        sub: sub.to_owned(),
        ..claims()
    });
    let mut request = Request::new(message);
    request
        .metadata_mut()
        .insert("authorization", format!("Bearer {token}").parse().unwrap());
    request
}

async fn ask_as(sub: &str, question: EvaluateRequest) -> Result<EvaluateResponse, Status> {
    client()
        .await
        .evaluate(as_caller(sub, question))
        .await
        .map(tonic::Response::into_inner)
}

async fn ask(question: EvaluateRequest) -> Result<EvaluateResponse, Status> {
    ask_as("platform", question).await
}

async fn allowed(question: EvaluateRequest) -> bool {
    ask(question)
        .await
        .expect("the question is answered")
        .decision
}

fn policies_of(answer: &EvaluateResponse) -> Vec<String> {
    let mut ids: Vec<String> = answer
        .context
        .iter()
        .flat_map(|context| context.reasons.iter())
        .map(|reason| reason.policy_id.clone())
        .collect();
    ids.sort();
    ids
}

/// The bot's own role links are its limit: one with no role is denied
/// what its owner holds.
#[tokio::test]
async fn a_bot_is_allowed_only_what_its_own_roles_allow() {
    assert!(!allowed(question(LEE, READ, ACME_ORG, Some(bot(IDLE)))).await);
    // The control: the bot holding the worker role is allowed, and
    // the answer names the owner's role and the bot's.
    let answer = ask(question(LEE, READ, ACME_ORG, Some(bot(HELPER))))
        .await
        .unwrap();
    assert!(answer.decision);
    assert_eq!(policies_of(&answer), ["helper-worker", "lee-member"]);
}

/// The owner is the ceiling: a bot holding the worker role does
/// nothing for an owner who holds no role.
#[tokio::test]
async fn a_bot_is_denied_what_its_owner_is_denied() {
    assert!(!allowed(question(MIA, READ, ACME_ORG, Some(bot(HELPER)))).await);
    // The control: the same bot for the owner who holds the role.
    assert!(allowed(question(LEE, READ, ACME_ORG, Some(bot(HELPER)))).await);
}

/// A question with no actor is decided for its subject alone, as it
/// was before actors.
#[tokio::test]
async fn a_question_with_no_actor_is_decided_for_its_subject_alone() {
    let answer = ask(question(LEE, READ, ACME_ORG, None)).await.unwrap();
    assert!(answer.decision);
    assert_eq!(policies_of(&answer), ["lee-member"]);
    assert!(!allowed(question(MIA, READ, ACME_ORG, None)).await);
}

/// An organization does nothing by itself: as a subject with no actor
/// it is refused as a principal the action does not apply to, which
/// the client reads as a denial (ADR-0167). The schema refuses an
/// `Iam::Org` principal too, so the outside service's case below is
/// the one only this rule refuses.
#[tokio::test]
async fn an_organization_with_no_actor_is_refused() {
    let refused = ask(question(ACME_ORG, READ, ACME_ORG, None))
        .await
        .unwrap_err();
    assert_eq!(refused.code(), Code::InvalidArgument);
    assert!(
        refused
            .message()
            .contains("does not apply to the principal"),
        "{}",
        refused.message()
    );
    // The control: the same question with its bot as actor is allowed.
    assert!(allowed(question(ACME_ORG, READ, ACME_ORG, Some(bot(HELPER)))).await);
}

/// An organization as owner is allowed what lies inside it, and its
/// bot's roles limit it: tenant isolation is its side.
#[tokio::test]
async fn an_organization_owns_what_lies_inside_it_and_its_bot_limits_it() {
    let inside = ask(question(ACME_ORG, READ, ACME_ORG, Some(bot(HELPER))))
        .await
        .unwrap();
    assert!(inside.decision);
    assert_eq!(policies_of(&inside), ["helper-worker"]);

    // Globex's bot holds the worker role in globex: the side of acme
    // lets it through and the bot's own tenant isolation does not.
    assert!(!allowed(question(ACME_ORG, READ, GLOBEX_ORG, Some(bot(RIVAL)))).await);
    // The control: globex's own question with its bot is allowed.
    assert!(allowed(question(GLOBEX_ORG, READ, GLOBEX_ORG, Some(bot(RIVAL)))).await);

    // Acme's side denies globex's resource, naming tenant isolation,
    // whatever the bot holds there.
    let outside = ask(question(ACME_ORG, READ, GLOBEX_ORG, Some(bot(HELPER))))
        .await
        .unwrap();
    assert!(!outside.decision);
    assert!(
        policies_of(&outside).contains(&"tenant-isolation".to_owned()),
        "{:?}",
        policies_of(&outside)
    );
}

/// The one kind of actor is a bot.
#[tokio::test]
async fn an_actor_that_is_not_a_bot_is_refused() {
    let person = Actor {
        r#type: "user".into(),
        ..bot(HELPER)
    };
    let refused = ask(question(LEE, READ, ACME_ORG, Some(person)))
        .await
        .unwrap_err();
    assert_eq!(refused.code(), Code::InvalidArgument);
    assert!(refused.message().contains("type"), "{}", refused.message());
    // The control: the same actor typed `bot`.
    assert!(allowed(question(LEE, READ, ACME_ORG, Some(bot(HELPER)))).await);
}

/// An actor named by any other GRN than a bot's is refused, so a
/// person cannot be passed off as a bot.
#[tokio::test]
async fn an_actor_whose_id_is_not_a_bots_grn_is_refused() {
    for id in [LEE.1, "helper", ACME] {
        let refused = ask(question(LEE, READ, ACME_ORG, Some(bot(id))))
            .await
            .unwrap_err();
        assert_eq!(refused.code(), Code::InvalidArgument, "{id}");
        assert!(
            refused.message().contains("GRN"),
            "{id}: {}",
            refused.message()
        );
    }
}

/// An `act` another issuer wrote names no bot garam declared.
#[tokio::test]
async fn an_actor_of_another_issuer_is_refused_and_one_naming_none_is_read() {
    let foreign = Actor {
        iss: "https://elsewhere.test".into(),
        ..bot(HELPER)
    };
    let refused = ask(question(LEE, READ, ACME_ORG, Some(foreign)))
        .await
        .unwrap_err();
    assert_eq!(refused.code(), Code::InvalidArgument);
    assert!(refused.message().contains("iss"), "{}", refused.message());

    // The controls: garam's issuer, and an `act` that names none.
    assert!(allowed(question(LEE, READ, ACME_ORG, Some(bot(HELPER)))).await);
    let unnamed = Actor {
        iss: String::new(),
        ..bot(HELPER)
    };
    assert!(allowed(question(LEE, READ, ACME_ORG, Some(unnamed))).await);
}

/// A service told no issuer trusts none: an actor naming one is
/// refused, so a service built without it fails closed.
#[tokio::test]
async fn a_service_trusting_no_issuer_refuses_an_actor_that_names_one() {
    let memory = Memory::new();
    let service = Service::new(memory.engine.clone(), Memory::new(), Memory::new());
    let verifier = Verifier::from_jwks(&jwks(&[signer()]), ISSUER).unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    tokio::spawn(
        Server::builder()
            .add_service(authenticated(service, verifier))
            .serve_with_incoming(TcpListenerStream::new(listener)),
    );
    let mut client = PolicyServiceClient::connect(format!("http://{address}"))
        .await
        .unwrap();

    let refused = client
        .evaluate(as_caller(
            "platform",
            question(LEE, READ, ACME_ORG, Some(bot(HELPER))),
        ))
        .await
        .unwrap_err();
    assert_eq!(refused.code(), Code::InvalidArgument);
    // The control: the same service answers the question without one.
    let answered = client
        .evaluate(as_caller("platform", question(LEE, READ, ACME_ORG, None)))
        .await
        .unwrap();
    assert!(answered.into_inner().decision);
}

/// A batch's actor is every entry's default, and an entry's own
/// replaces it; a refused actor refuses its entry alone.
#[tokio::test]
async fn a_batch_reads_its_actor_as_a_default_an_entry_replaces() {
    let entry = |actor: Option<Actor>| Evaluation {
        actor,
        ..Evaluation::default()
    };
    let batch = EvaluationsRequest {
        subject: question(LEE, READ, ACME_ORG, None).subject,
        action: question(LEE, READ, ACME_ORG, None).action,
        resource: question(LEE, READ, ACME_ORG, None).resource,
        actor: Some(bot(IDLE)),
        evaluations: vec![
            entry(None),
            entry(Some(bot(HELPER))),
            entry(Some(Actor {
                r#type: "user".into(),
                ..bot(HELPER)
            })),
        ],
        ..EvaluationsRequest::default()
    };

    let answers = client()
        .await
        .evaluations(as_caller("platform", batch))
        .await
        .unwrap()
        .into_inner()
        .evaluations;

    let decisions: Vec<bool> = answers.iter().map(|answer| answer.decision).collect();
    assert_eq!(decisions, [false, true, false]);
    let refusal = &answers[2].context.as_ref().unwrap().reasons[0];
    assert!(refusal.error.contains("type"), "{}", refusal.error);
}

/// For an outside service the bot is the caller its registration names
/// by the bot's GRN, so the organization's permit for that caller is
/// the bot's side.
#[tokio::test]
async fn an_outside_services_bot_is_the_caller_named_by_its_grn() {
    let caller = |name: &'static str| ("Sandbox::Caller", name);
    let wake = |who: Named, actor: Option<Actor>| question(who, WAKE, BOX, actor);

    let allowed = ask_as("mvmd-node", wake(caller(LEE.1), Some(bot(HELPER))))
        .await
        .unwrap();
    assert!(allowed.decision);
    assert_eq!(policies_of(&allowed), ["wake-0", "wake-1"]);
    // The idle bot is permitted nothing on the Sandbox.
    let denied = ask_as("mvmd-node", wake(caller(LEE.1), Some(bot(IDLE))))
        .await
        .unwrap();
    assert!(!denied.decision);
    // The control: lee asking alone, as before actors.
    let alone = ask_as("mvmd-node", wake(caller(LEE.1), None))
        .await
        .unwrap();
    assert!(alone.decision);
}

/// A token whose `sub` is an organization reaches a node as a caller
/// named by the organization's GRN: with its bot it is decided as an
/// organization, and alone it is refused.
#[tokio::test]
async fn an_outside_services_caller_named_by_an_organization_asks_only_with_its_bot() {
    let org = ("Sandbox::Caller", ACME);
    // Acme permits a caller named by its own GRN, so without the rule
    // an organization alone would be allowed.
    assert_eq!(sandbox_permits().len(), 3);

    let alone = ask_as("mvmd-node", question(org, WAKE, BOX, None))
        .await
        .unwrap_err();
    assert_eq!(alone.code(), Code::InvalidArgument);
    assert!(
        alone.message().contains("does not apply to the principal"),
        "{}",
        alone.message()
    );

    let with_bot = ask_as("mvmd-node", question(org, WAKE, BOX, Some(bot(HELPER))))
        .await
        .unwrap();
    assert!(with_bot.decision);
    assert_eq!(policies_of(&with_bot), ["wake-1"]);
    let with_idle = ask_as("mvmd-node", question(org, WAKE, BOX, Some(bot(IDLE))))
        .await
        .unwrap();
    assert!(!with_idle.decision);
}
