//! A question a bot asks for its owner, with `actor` naming the bot
//! (ADR-0362 decision 6, ADR-0367), over a real gRPC connection with
//! the stores held in memory: this suite reads no database.

#![cfg(test)]

mod caller_tokens;
mod held;

use std::collections::BTreeMap;
use std::str::FromStr;

use caller_tokens::{Claims, ISSUER, claims, jwks, signer};
use cedar_policy::{EntityId, EntityTypeName, EntityUid, EvalResult, Policy, PolicyId};
use decision::{
    BatchSource, Cause, Engine, EntitySlice, EntitySource, OrgGrn, OrgPolicies, PolicySource, Role,
    RoleLink, RoleScope,
};
use entity::{Applied, EntityChange, Error};
use held::Held;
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
/// Suspended in acme: the links are still there, the membership is not.
const SUE: Named = ("Iam::User", "grn:acme/iam/user/sue");
/// A member of acme holding no role, whom a permit lets read.
const NOA: Named = ("Iam::User", "grn:acme/iam/user/noa");
/// Lee's bot, registered with acme and holding the worker role.
const HELPER: &str = "grn:acme/iam/bot/helper";
/// Lee's bot, holding no role.
const IDLE: &str = "grn:acme/iam/bot/idle";
/// Mia's bot, holding the worker role.
const MIAS: &str = "grn:acme/iam/bot/mias";
/// Sue's bot, suspended with her owner, its worker link still there.
const SUES: &str = "grn:acme/iam/bot/sues";
/// Acme's own bot, declared by the organization, holding the worker
/// role. It has no owner, so it acts for acme.
const HOUSE: &str = "grn:acme/iam/bot/house";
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

/// Lets noa read acme.
fn noa_reads() -> Policy {
    let text = format!(
        r#"permit (principal == Iam::User::"{}", action == Iam::Action::"document.read", resource in Iam::Org::"{ACME}");"#,
        NOA.1
    );
    Policy::parse(Some(PolicyId::new("noa-reads")), text).unwrap()
}

/// Keeps every bot of acme from one tool.
fn no_shell() -> Policy {
    let text = r#"forbid (principal, action == Iam::Action::"bot.tool-call", resource) when { context.tool == "shell" };"#;
    Policy::parse(Some(PolicyId::new("no-shell")), text).unwrap()
}

/// Two organizations held in memory: what the store would answer.
#[derive(Clone)]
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
                link("mias-worker", Role::Worker, ("Iam::Bot", MIAS), ACME_ORG),
                link("house-worker", Role::Worker, ("Iam::Bot", HOUSE), ACME_ORG),
                link("sue-member", Role::Member, SUE, ACME_ORG),
                link("sues-worker", Role::Worker, ("Iam::Bot", SUES), ACME_ORG),
            ],
            guardrails: vec![no_shell()],
            permits: [sandbox_permits(), vec![noa_reads()]].concat(),
            earlier: Default::default(),
            both: Default::default(),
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
        for (user, parents) in [
            (LEE.1, vec![members(ACME)]),
            (MIA.1, vec![members(ACME)]),
            (NOA.1, vec![members(ACME)]),
            (SUE.1, vec![]),
        ] {
            list.push(json!({
                "uid": {"type": "Iam::User", "id": user},
                "attrs": {},
                "parents": parents,
            }));
        }
        for (bot, home, owner) in [
            (HELPER, ACME, Some(LEE.1)),
            (IDLE, ACME, Some(LEE.1)),
            (MIAS, ACME, Some(MIA.1)),
            (HOUSE, ACME, None),
            (RIVAL, GLOBEX, None),
        ] {
            let mut attrs = json!({"org": org(home)});
            if let Some(owner) = owner {
                attrs["owner"] = json!({"__entity": {"type": "Iam::User", "id": owner}});
            }
            list.push(json!({
                "uid": {"type": "Iam::Bot", "id": bot},
                "attrs": attrs,
                "parents": [members(home), in_org(home)],
            }));
        }
        list.push(json!({
            "uid": {"type": "Iam::Bot", "id": SUES},
            "attrs": {
                "org": org(ACME),
                "owner": {"__entity": {"type": "Iam::User", "id": SUE.1}},
            },
            "parents": [],
        }));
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

impl BatchSource for Memory {
    type Held = Held<Self>;

    async fn hold(&self, named: &[EntityUid]) -> Result<Held<Self>, Cause> {
        Ok(Held::of(self.clone(), named))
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
        asked_before: String::new(),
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
    assert!(!allowed(question(MIA, READ, ACME_ORG, Some(bot(MIAS)))).await);
    // The control: a bot of the same role for the owner who holds one.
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
    assert!(allowed(question(ACME_ORG, READ, ACME_ORG, Some(bot(HOUSE)))).await);
}

/// An organization as owner is allowed what lies inside it, and its
/// bot's roles limit it: tenant isolation is its side.
#[tokio::test]
async fn an_organization_owns_what_lies_inside_it_and_its_bot_limits_it() {
    let inside = ask(question(ACME_ORG, READ, ACME_ORG, Some(bot(HOUSE))))
        .await
        .unwrap();
    assert!(inside.decision);
    assert_eq!(policies_of(&inside), ["house-worker"]);

    // Globex's bot holds the worker role in globex and acts for
    // globex: asked of acme's resource, globex's side denies it.
    assert!(!allowed(question(GLOBEX_ORG, READ, ACME_ORG, Some(bot(RIVAL)))).await);
    // The control: globex's own question with its bot is allowed.
    assert!(allowed(question(GLOBEX_ORG, READ, GLOBEX_ORG, Some(bot(RIVAL)))).await);

    // Acme's side denies globex's resource, naming tenant isolation,
    // whatever the bot holds there.
    let outside = ask(question(ACME_ORG, READ, GLOBEX_ORG, Some(bot(HOUSE))))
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

/// The bot is the subject's: one registered by another member, an
/// organization's own bot asked for a person, a person's bot asked for
/// an organization, another organization's bot and a bot the store does
/// not hold are refused, and each has its control that is answered.
#[tokio::test]
async fn an_actor_whose_bot_is_not_the_subjects_is_refused() {
    for (name, who, bot_id) in [
        ("another member's bot", LEE, MIAS),
        ("a bot of the organization for a person", LEE, HOUSE),
        ("a person's bot for the organization", ACME_ORG, HELPER),
        (
            "another organization's bot for an organization",
            GLOBEX_ORG,
            HOUSE,
        ),
        (
            "a bot the store does not hold",
            LEE,
            "grn:acme/iam/bot/ghost",
        ),
    ] {
        let refused = ask(question(who, READ, ACME_ORG, Some(bot(bot_id))))
            .await
            .unwrap_err();
        assert_eq!(refused.code(), Code::InvalidArgument, "{name}");
        assert!(
            refused.message().contains("not the subject's"),
            "{name}: {}",
            refused.message()
        );
        assert!(
            String::from_utf8_lossy(refused.details()).contains("ACTOR_NOT_SUBJECTS"),
            "{name}: the cause is named beside the message"
        );
    }
    // The controls: the subject's own bot, whether a member's or the
    // organization's.
    assert!(allowed(question(LEE, READ, ACME_ORG, Some(bot(HELPER)))).await);
    assert!(allowed(question(ACME_ORG, READ, ACME_ORG, Some(bot(HOUSE)))).await);
}

/// A batch refuses an entry whose bot is not the subject's, and that
/// entry alone.
#[tokio::test]
async fn a_batch_refuses_the_entry_whose_bot_is_not_the_subjects() {
    let entry = |actor: Actor| Evaluation {
        actor: Some(actor),
        ..Evaluation::default()
    };
    let batch = EvaluationsRequest {
        subject: question(LEE, READ, ACME_ORG, None).subject,
        action: question(LEE, READ, ACME_ORG, None).action,
        resource: question(LEE, READ, ACME_ORG, None).resource,
        evaluations: vec![entry(bot(HELPER)), entry(bot(MIAS))],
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
    assert_eq!(decisions, [true, false]);
    let refusal = &answers[1].context.as_ref().unwrap().reasons[0];
    assert!(
        refusal.error.contains("not the subject's"),
        "{}",
        refusal.error
    );
}

fn with_context(
    mut question: EvaluateRequest,
    fields: &[(&str, prost_types::Value)],
) -> EvaluateRequest {
    question.context = Some(prost_types::Struct {
        fields: fields
            .iter()
            .map(|(name, value)| ((*name).to_owned(), value.clone()))
            .collect(),
    });
    question
}

fn text(value: &str) -> prost_types::Value {
    prost_types::Value {
        kind: Some(prost_types::value::Kind::StringValue(value.to_owned())),
    }
}

fn flag(value: bool) -> prost_types::Value {
    prost_types::Value {
        kind: Some(prost_types::value::Kind::BoolValue(value)),
    }
}

/// A person is the principal of what a bot does only as the owner a bot
/// acts for (ADR-0374 decision 4): the service says whether the
/// question names an actor, and a person who names none is denied what
/// their role holds, whatever the question's own context says.
#[tokio::test]
async fn a_person_is_allowed_what_a_bot_does_only_with_the_bot_named() {
    let helper = ("Iam::Bot", HELPER);
    let tool = [("tool", text("github"))];

    let with_actor = with_context(
        question(LEE, "iam:bot.tool-call", helper, Some(bot(HELPER))),
        &tool,
    );
    assert!(allowed(with_actor).await, "the owner with its bot");

    let alone = with_context(question(LEE, "iam:bot.tool-call", helper, None), &tool);
    assert!(!allowed(alone).await, "a person with no actor");

    // The caller does not say it: `acted` it sends is overwritten.
    let forged = with_context(
        question(LEE, "iam:bot.tool-call", helper, None),
        &[("tool", text("github")), ("acted", flag(true))],
    );
    assert!(!allowed(forged).await, "a person who says they acted");

    let sent = with_context(question(LEE, "iam:message.send", helper, None), &[]);
    assert!(
        !allowed(sent).await,
        "a person's message.send with no actor"
    );
    let sent_by_bot = with_context(
        question(LEE, "iam:message.send", helper, Some(bot(HELPER))),
        &[],
    );
    assert!(
        allowed(sent_by_bot).await,
        "the owner's message.send with its bot"
    );
}

/// An answer as text: the decision, the policies that made it and any
/// fault.
fn said(answer: &EvaluateResponse) -> String {
    let faults: Vec<&str> = answer
        .context
        .iter()
        .flat_map(|context| context.reasons.iter())
        .map(|reason| reason.error.as_str())
        .filter(|fault| !fault.is_empty())
        .collect();
    format!("{} {:?} {faults:?}", answer.decision, policies_of(answer))
}

/// Bots asked for their owners, a suspended member and that member's
/// bot, contexts and questions without permits: a batch answers each as
/// it is answered alone, whichever is asked first.
#[tokio::test]
async fn a_batch_answers_each_question_as_it_is_answered_alone() {
    let tool = |name: &str, actor: Option<Actor>| {
        with_context(
            question(LEE, "iam:bot.tool-call", ("Iam::Bot", HELPER), actor),
            &[("tool", text(name)), ("acted", flag(true))],
        )
    };
    let read = |who: Named, actor: Option<&str>| question(who, READ, ACME_ORG, actor.map(bot));
    let mut asked = vec![
        ("a member", true, read(LEE, None)),
        ("a member with no role", false, read(MIA, None)),
        ("a member's bot", true, read(LEE, Some(HELPER))),
        ("a member's bot with no role", false, read(LEE, Some(IDLE))),
        ("a bot over its owner", false, read(MIA, Some(MIAS))),
        ("another member's bot", false, read(LEE, Some(MIAS))),
        ("the organization's bot", true, read(ACME_ORG, Some(HOUSE))),
        ("the organization alone", false, read(ACME_ORG, None)),
        (
            "another organization's bot",
            false,
            read(GLOBEX_ORG, Some(RIVAL)),
        ),
        ("a suspended member", false, read(SUE, None)),
        ("a suspended member's bot", false, read(SUE, Some(SUES))),
        ("a tool", true, tool("github", Some(bot(HELPER)))),
        ("a forbidden tool", false, tool("shell", Some(bot(HELPER)))),
        ("a tool with no bot", false, tool("github", None)),
        ("a permitted member", true, read(NOA, None)),
        (
            "a permitted member without permits",
            false,
            EvaluateRequest {
                without_permits: true,
                ..read(NOA, None)
            },
        ),
    ];
    for _ in 0..2 {
        asked.reverse();
        let entries = asked.iter().map(|(_, _, one)| Evaluation {
            subject: one.subject.clone(),
            action: one.action.clone(),
            resource: one.resource.clone(),
            context: one.context.clone(),
            actor: one.actor.clone(),
            without_permits: Some(one.without_permits),
            ..Evaluation::default()
        });
        let batch = EvaluationsRequest {
            evaluations: entries.collect(),
            ..EvaluationsRequest::default()
        };

        let answers = client()
            .await
            .evaluations(as_caller("platform", batch))
            .await
            .unwrap()
            .into_inner()
            .evaluations;

        assert_eq!(answers.len(), asked.len());
        for ((name, allowed, one), answer) in asked.iter().zip(&answers) {
            assert_eq!(answer.decision, *allowed, "{name}: {}", said(answer));
            match ask(one.clone()).await {
                Ok(alone) => assert_eq!(said(answer), said(&alone), "{name}"),
                // Refused alone, and in a batch denied with that fault.
                Err(refused) => {
                    let fault = &answer.context.as_ref().unwrap().reasons[0].error;
                    assert_eq!(fault, refused.message(), "{name}");
                }
            }
        }
    }
}
