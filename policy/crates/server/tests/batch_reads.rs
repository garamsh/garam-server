//! What a batch of questions reads, over a real gRPC connection with the
//! stores faked: this suite reads no database.

#![cfg(test)]

mod caller_tokens;

use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use caller_tokens::*;
use cedar_policy::{EntityUid, PolicyId};
use decision::{
    Cause, Engine, EntitySlice, EntitySource, OrgGrn, OrgPolicies, PolicySource, Role, RoleLink,
    RoleScope,
};
use entity::{Applied, EntityChange, Error};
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

/// Acme's stores: how often its policies were read, and the links a test
/// may take away between two batches.
#[derive(Clone)]
struct Acme {
    engine: Engine,
    links: Arc<Mutex<Vec<RoleLink>>>,
    policy_reads: Arc<AtomicUsize>,
    slice_reads: Arc<AtomicU64>,
    broken: Arc<AtomicBool>,
}

impl PolicySource for Acme {
    async fn active(&self, _: &OrgGrn) -> Result<OrgPolicies, Cause> {
        self.policy_reads.fetch_add(1, Ordering::SeqCst);
        if self.broken.load(Ordering::SeqCst) {
            return Err("the policy store is down".into());
        }
        Ok(OrgPolicies {
            links: self.links.lock().unwrap().clone(),
            ..OrgPolicies::default()
        })
    }
}

impl EntitySource for Acme {
    async fn slice(&self, _: &EntityUid, _: &EntityUid) -> Result<EntitySlice, Cause> {
        // Each read is quicker than the one before, so the answers are
        // ready in another order than they were asked in.
        let nth = self.slice_reads.fetch_add(1, Ordering::SeqCst);
        tokio::time::sleep(Duration::from_millis(20_u64.saturating_sub(nth * 3))).await;
        Ok(EntitySlice {
            entities: self.engine.entities(directory())?,
            org: Some(OrgGrn::new(ACME)),
        })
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

/// Acme, its repository, a member of it and a user who is not one.
fn directory() -> Value {
    let org = json!({"__entity": {"type": "Iam::Org", "id": ACME}});
    let members = json!({"__entity": {"type": "Iam::OrgMembers", "id": ACME}});
    let entry = |entity_type: &str, id: &str, attrs: Value, parents: &[(&str, &str)]| {
        let parents: Vec<Value> = parents
            .iter()
            .map(|(parent, of)| json!({"type": parent, "id": of}))
            .collect();
        json!({"uid": {"type": entity_type, "id": id}, "attrs": attrs, "parents": parents})
    };
    json!([
        entry("Iam::OrgMembers", ACME, json!({}), &[]),
        entry(
            "Iam::Org",
            ACME,
            json!({"org": org, "members": members}),
            &[]
        ),
        entry(
            "Codehub::Repo",
            REPO,
            json!({"org": org}),
            &[("Iam::Org", ACME)]
        ),
        entry("Iam::User", MEMBER, json!({}), &[("Iam::OrgMembers", ACME)]),
        entry("Iam::User", OUTSIDER, json!({}), &[]),
    ])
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

async fn served() -> (PolicyServiceClient<Channel>, Acme) {
    let engine = Engine::load().unwrap();
    let uid = |t: &str, id: &str| format!("{t}::\"{id}\"").parse::<EntityUid>().unwrap();
    let link = RoleLink {
        id: PolicyId::new("link-lee-acme"),
        role: Role::Member,
        scope: RoleScope::Organization,
        principal: uid("Iam::User", MEMBER),
        resource: uid("Iam::Org", ACME),
    };
    let stores = Acme {
        engine: engine.clone(),
        links: Arc::new(Mutex::new(vec![link])),
        policy_reads: Arc::default(),
        slice_reads: Arc::default(),
        broken: Arc::default(),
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

fn signed(batch: EvaluationsRequest) -> Request<EvaluationsRequest> {
    let token = signer().sign(&Claims {
        sub: CODEHUB.to_owned(),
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
async fn a_batch_reads_policies_once_and_answers_in_the_order_asked() {
    let (mut client, stores) = served().await;
    let asked = may_read(&[MEMBER, OUTSIDER, OUTSIDER, MEMBER, MEMBER, OUTSIDER]);

    let answers = decisions(&mut client, asked).await;

    assert_eq!(answers, [true, false, false, true, true, false]);
    assert_eq!(stores.policy_reads.load(Ordering::SeqCst), 1);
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
