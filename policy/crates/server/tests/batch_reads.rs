//! What a batch of questions reads, over a real gRPC connection with the
//! stores faked: this suite reads no database.

#![cfg(test)]

mod caller_tokens;
mod held;

use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use caller_tokens::*;
use cedar_policy::{EntityUid, Policy, PolicyId};
use decision::{
    BatchSource, Cause, Engine, EntitySlice, EntitySource, OrgGrn, OrgPolicies, PolicySource, Role,
    RoleLink, RoleScope,
};
use entity::{Applied, EntityChange, Error};
use held::Held;
use serde_json::{Value, json};
use server::proto::policy_service_client::PolicyServiceClient;
use server::proto::{Action, Evaluation, EvaluationsRequest, Resource, Subject};
use server::{EntitySink, Service, Verifier, authenticated};
use tokio::net::TcpListener;
use tokio_stream::wrappers::TcpListenerStream;
use tonic::Request;
use tonic::transport::{Channel, Server};

const ACME: &str = "grn:root/iam/org/acme";
const CODEHUB: &str = "grn:acme/iam/installation/codehub";
const REPO: &str = "grn:acme/codehub/repo/4821";
const MEMBER: &str = "grn:root/iam/user/lee";
const OUTSIDER: &str = "grn:root/iam/user/kim";
/// In acme like the member, and in the listing of the page.
const LISTED: &str = "grn:root/iam/user/noa";
const PAGE: &str = "grn:acme/iam/document/plan";
const LISTING: &str = "grn:acme/iam/listing/plan-view";
/// What makes the page one of those listed only, as the platform writes
/// it.
const LISTED_ONLY: &str = r#"forbid (
    principal,
    action,
    resource in Iam::Document::"grn:acme/iam/document/plan"
) unless { principal in Iam::Listing::"grn:acme/iam/listing/plan-view" };"#;

/// A new page reaching the stores while a batch is answered, its
/// restriction before the page as the platform delivers them.
#[derive(Clone)]
struct Arrival {
    /// The read of entities it comes just before.
    at: u64,
    restriction: Option<Policy>,
}

/// Acme's stores: how often its policies were read, and the links a test
/// may take away between two batches.
#[derive(Clone)]
struct Acme {
    engine: Engine,
    links: Arc<Mutex<Vec<RoleLink>>>,
    policy_reads: Arc<AtomicUsize>,
    slice_reads: Arc<AtomicU64>,
    /// How many entities each read ahead of a batch was told of.
    ahead: Arc<Mutex<Vec<usize>>>,
    broken: Arc<AtomicBool>,
    /// The read of entities that fails.
    unreadable: Arc<Mutex<Option<u64>>>,
    guardrails: Arc<Mutex<Vec<Policy>>>,
    arriving: Arc<Mutex<Option<Arrival>>>,
    page_held: Arc<AtomicBool>,
}

impl PolicySource for Acme {
    async fn active(&self, _: &OrgGrn) -> Result<OrgPolicies, Cause> {
        self.policy_reads.fetch_add(1, Ordering::SeqCst);
        if self.broken.load(Ordering::SeqCst) {
            return Err("the policy store is down".into());
        }
        Ok(OrgPolicies {
            links: self.links.lock().unwrap().clone(),
            guardrails: self.guardrails.lock().unwrap().clone(),
            ..OrgPolicies::default()
        })
    }
}

impl EntitySource for Acme {
    async fn slice(&self, _: &EntityUid, resource: &EntityUid) -> Result<EntitySlice, Cause> {
        // Each read is quicker than the one before, so the answers are
        // ready in another order than they were asked in.
        let nth = self.slice_reads.fetch_add(1, Ordering::SeqCst);
        tokio::time::sleep(Duration::from_millis(20_u64.saturating_sub(nth * 3))).await;
        if *self.unreadable.lock().unwrap() == Some(nth) {
            return Err("the entity store is down".into());
        }
        let arrived = self
            .arriving
            .lock()
            .unwrap()
            .take_if(|arrival| arrival.at == nth);
        if let Some(arrival) = arrived {
            self.guardrails.lock().unwrap().extend(arrival.restriction);
            self.page_held.store(true, Ordering::SeqCst);
        }
        let entities = self
            .engine
            .entities(directory(self.page_held.load(Ordering::SeqCst)))?;
        let org = entities.get(resource).map(|_| OrgGrn::new(ACME));
        Ok(EntitySlice { entities, org })
    }
}

impl BatchSource for Acme {
    type Held = Held<Self>;

    async fn hold(&self, named: &[EntityUid]) -> Result<Held<Self>, Cause> {
        self.ahead.lock().unwrap().push(named.len());
        Ok(Held::of(self.clone(), named))
    }
}

impl EntitySink for Acme {
    async fn apply(&self, _: &[EntityChange]) -> Result<Applied, Error> {
        Ok(Applied {
            written: 0,
            dropped: 0,
        })
    }
}

/// Acme, its repository, two members of it and a user who is not one,
/// and the page where the store holds it.
fn directory(page_held: bool) -> Value {
    let org = json!({"__entity": {"type": "Iam::Org", "id": ACME}});
    let members = json!({"__entity": {"type": "Iam::OrgMembers", "id": ACME}});
    let entry = |entity_type: &str, id: &str, attrs: Value, parents: &[(&str, &str)]| {
        let parents: Vec<Value> = parents
            .iter()
            .map(|(parent, of)| json!({"type": parent, "id": of}))
            .collect();
        json!({"uid": {"type": entity_type, "id": id}, "attrs": attrs, "parents": parents})
    };
    let mut held = vec![
        entry("Iam::OrgMembers", ACME, json!({}), &[]),
        entry(
            "Iam::Org",
            ACME,
            json!({"org": org, "members": members}),
            &[],
        ),
        entry(
            "Codehub::Repo",
            REPO,
            json!({"org": org}),
            &[("Iam::Org", ACME)],
        ),
        entry("Iam::User", MEMBER, json!({}), &[("Iam::OrgMembers", ACME)]),
        entry("Iam::User", OUTSIDER, json!({}), &[]),
        entry(
            "Iam::User",
            LISTED,
            json!({}),
            &[("Iam::OrgMembers", ACME), ("Iam::Listing", LISTING)],
        ),
        entry(
            "Iam::Listing",
            LISTING,
            json!({"org": org}),
            &[("Iam::Org", ACME)],
        ),
    ];
    if page_held {
        held.push(entry(
            "Iam::Document",
            PAGE,
            json!({"org": org}),
            &[("Iam::Org", ACME)],
        ));
    }
    Value::Array(held)
}

fn may_read(subjects: &[&str]) -> EvaluationsRequest {
    EvaluationsRequest {
        evaluations: subjects
            .iter()
            .map(|subject| Evaluation {
                subject: Some(Subject {
                    r#type: "Iam::User".into(),
                    id: (*subject).into(),
                }),
                ..Evaluation::default()
            })
            .collect(),
        action: Some(Action {
            name: "codehub:repo.read".into(),
        }),
        resource: Some(Resource {
            r#type: "Codehub::Repo".into(),
            id: REPO.into(),
            ..Resource::default()
        }),
        ..EvaluationsRequest::default()
    }
}

/// May each of these read the documents of this resource?
fn may_open(asked: &[(&str, &str, &str)]) -> EvaluationsRequest {
    let evaluations = asked
        .iter()
        .map(|(subject, entity_type, id)| Evaluation {
            subject: Some(Subject {
                r#type: "Iam::User".into(),
                id: (*subject).into(),
            }),
            resource: Some(Resource {
                r#type: (*entity_type).into(),
                id: (*id).into(),
                ..Resource::default()
            }),
            ..Evaluation::default()
        })
        .collect();
    EvaluationsRequest {
        evaluations,
        action: Some(Action {
            name: "iam:document.read".into(),
        }),
        ..EvaluationsRequest::default()
    }
}

async fn served() -> (PolicyServiceClient<Channel>, Acme) {
    let engine = Engine::load().unwrap();
    let uid = |t: &str, id: &str| format!("{t}::\"{id}\"").parse::<EntityUid>().unwrap();
    let link = |id: &str, user: &str| RoleLink {
        id: PolicyId::new(id),
        role: Role::Member,
        scope: RoleScope::Organization,
        principal: uid("Iam::User", user),
        resource: uid("Iam::Org", ACME),
    };
    let stores = Acme {
        engine: engine.clone(),
        links: Arc::new(Mutex::new(vec![
            link("link-lee-acme", MEMBER),
            link("link-noa-acme", LISTED),
        ])),
        policy_reads: Arc::default(),
        slice_reads: Arc::default(),
        ahead: Arc::default(),
        broken: Arc::default(),
        unreadable: Arc::default(),
        guardrails: Arc::default(),
        arriving: Arc::default(),
        page_held: Arc::default(),
    };
    let service = Service::new(engine, stores.clone(), stores.clone());
    let verifier = Verifier::from_jwks(&jwks(&[signer()]), ISSUER).unwrap();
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
    (PolicyServiceClient::new(channel), stores)
}

/// The batch as the service whose action it asks sends it.
fn signed(batch: EvaluationsRequest) -> Request<EvaluationsRequest> {
    let of_repo = batch.resource.is_some();
    let token = signer().sign(&Claims {
        sub: if of_repo { CODEHUB } else { "platform" }.to_owned(),
        ..claims()
    });
    let mut request = Request::new(batch);
    request
        .metadata_mut()
        .insert("authorization", format!("Bearer {token}").parse().unwrap());
    request
}

async fn decisions(
    client: &mut PolicyServiceClient<Channel>,
    batch: EvaluationsRequest,
) -> Vec<bool> {
    client
        .evaluations(signed(batch))
        .await
        .unwrap()
        .into_inner()
        .evaluations
        .iter()
        .map(|answer| answer.decision)
        .collect()
}

#[tokio::test]
async fn a_batch_reads_each_store_once_and_answers_in_the_order_asked() {
    let (mut client, stores) = served().await;
    let asked = may_read(&[MEMBER, OUTSIDER, OUTSIDER, MEMBER, MEMBER, OUTSIDER]);

    let answers = decisions(&mut client, asked).await;

    assert_eq!(answers, [true, false, false, true, true, false]);
    assert_eq!(stores.policy_reads.load(Ordering::SeqCst), 1);
    assert_eq!(
        *stores.ahead.lock().unwrap(),
        [12],
        "the subject and the resource of each question, in one read"
    );
}

#[tokio::test]
async fn the_next_batch_reads_policies_again_and_sees_a_revocation() {
    let (mut client, stores) = served().await;
    assert_eq!(
        decisions(&mut client, may_read(&[MEMBER, MEMBER])).await,
        [true, true]
    );

    stores.links.lock().unwrap().clear();

    assert_eq!(
        decisions(&mut client, may_read(&[MEMBER, MEMBER])).await,
        [false, false]
    );
    assert_eq!(stores.policy_reads.load(Ordering::SeqCst), 2);
}

/// A read that fails answers the whole call with its fault and allows
/// nothing, and the next batch reads again.
#[tokio::test]
async fn a_batch_whose_policies_cannot_be_read_allows_nothing() {
    let (mut client, stores) = served().await;
    stores.broken.store(true, Ordering::SeqCst);

    let answered = client
        .evaluations(signed(may_read(&[MEMBER, MEMBER, MEMBER])))
        .await;

    assert!(answered.is_err(), "{answered:?}");
    stores.broken.store(false, Ordering::SeqCst);
    assert_eq!(decisions(&mut client, may_read(&[MEMBER])).await, [true]);
}

/// One question whose entities cannot be read fails the whole call, the
/// questions that could be read included, and the next batch reads again.
#[tokio::test]
async fn a_batch_with_entities_that_cannot_be_read_allows_nothing() {
    let (mut client, stores) = served().await;
    *stores.unreadable.lock().unwrap() = Some(1);

    let answered = client
        .evaluations(signed(may_read(&[MEMBER, MEMBER, MEMBER])))
        .await;

    assert!(answered.is_err(), "{answered:?}");
    assert_eq!(
        decisions(&mut client, may_read(&[MEMBER, MEMBER, MEMBER])).await,
        [true, true, true]
    );
}

/// A page for those listed only arrives while a batch is answered, its
/// restriction and then the page, once enough of the organization's
/// questions were taken that some are done with. Whoever finds the page
/// finds it restricted.
#[tokio::test]
async fn a_restricted_page_arriving_during_a_batch_opens_to_those_listed_alone() {
    const BEFORE: usize = 8;
    let mut asked = vec![(MEMBER, "Iam::Org", ACME); BEFORE];
    asked.push((MEMBER, "Iam::Document", PAGE));
    asked.push((LISTED, "Iam::Document", PAGE));
    // The control: a page that arrives with no restriction opens to both.
    for (restriction, member_opens) in [(Some(LISTED_ONLY), false), (None, true)] {
        let (mut client, stores) = served().await;
        *stores.arriving.lock().unwrap() = Some(Arrival {
            at: BEFORE as u64,
            restriction: restriction
                .map(|text| Policy::parse(Some(PolicyId::new("doc-listed")), text).unwrap()),
        });

        let answers = decisions(&mut client, may_open(&asked)).await;

        assert!(stores.page_held.load(Ordering::SeqCst), "the page arrived");
        assert_eq!(answers[..BEFORE], [true; BEFORE]);
        assert_eq!(
            answers[BEFORE..],
            [member_opens, true],
            "the member and the one listed, of a page with {restriction:?}"
        );
        assert_eq!(stores.policy_reads.load(Ordering::SeqCst), 1);
    }
}
