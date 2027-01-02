use std::sync::Arc;

use cedar_policy::EntityUid;
use decision::{
    BatchSource, Decision, Engine, EntityRef, EntitySource, Evaluation, Gathered, OnePass, OrgGrn,
    Outcome, PolicySource, Reason, entity_uid,
};
use futures_util::stream::{self, StreamExt, TryStreamExt};
use serde_json::json;
use tokio::sync::Semaphore;
use tonic::{Request, Response, Status};

use crate::caller::{Principal, Refusal};
use crate::entity_changes::{parse, within};
use crate::entity_sink::EntitySink;
use crate::outside::{Fixed, Registration};
use crate::policy_write::Stores;
use crate::proto;
use crate::proto::policy_service_server::PolicyService;
use crate::status::{ServiceError, to_status};

/// The most evaluations one request holds: a page, not a table.
const MAX_EVALUATIONS: usize = 1000;

/// How many of one batch's questions are read and decided at once.
const QUESTIONS_AT_ONCE: usize = 4;

/// How many questions of all batches together are read and decided at
/// once. Each holds a connection while it reads, so this leaves some of
/// the pool to the calls that are no batch.
const BATCHED_QUESTIONS_AT_ONCE: usize = 8;
/// How many writes of policies are decided and stored at once. Each
/// holds a connection, while it waits for its organization too.
const WRITES_AT_ONCE: usize = 4;
/// How many questions of a batch are posed before the thread is let go,
/// a few milliseconds of work.
const POSED_AT_ONCE: usize = 32;
/// The most changes one request holds.
pub(crate) const MAX_CHANGES: usize = 1000;
/// The one kind of actor a question names (ADR-0362 decision 6).
const ACTOR_TYPE: &str = "bot";
/// The entity type a bot is, and an actor's GRN names.
const BOT_TYPE: &str = "Iam::Bot";
/// The entity type an organization is.
const ORG_TYPE: &str = "Iam::Org";

/// Serves `garam.policy.v1`. No read outlives its request, as no cache
/// exists, so both `Read` options answer what `READ_CURRENT` promises.
#[derive(Debug, Clone)]
pub struct Service<P, E> {
    pub(crate) engine: Engine,
    /// The stored texts a list and a read have read.
    pub(crate) readings: std::sync::Arc<grant::Readings>,
    pub(crate) policies: P,
    pub(crate) entities: E,
    pub(crate) stores: Option<Stores>,
    pub(crate) recorder: Option<audit::Recorder>,
    pub(crate) actor_issuer: Option<String>,
    batched: Arc<Semaphore>,
    pub(crate) writes: Arc<Semaphore>,
}

/// Who acted for the subject of a call, as its record names them.
#[derive(Debug, Clone, Default)]
pub(crate) struct Acting {
    /// The bot's GRN.
    pub(crate) bot: Option<String>,
    /// The GRNs of who asked it, in order.
    pub(crate) askers: Vec<String>,
}

impl<P, E> Service<P, E> {
    /// Trusts `issuer` as the `iss` of a question's actor, the issuer
    /// whose tokens name the bot in `act` (ADR-0366). Without it an
    /// actor naming any issuer is refused.
    #[must_use]
    pub fn trusting_actors_of(mut self, issuer: impl Into<String>) -> Self {
        self.actor_issuer = Some(issuer.into());
        self
    }

    /// Gives the service the recorder every denial is recorded to
    /// (ADR-0148) and the audit read reads from. Without it nothing is
    /// recorded and the read answers `UNAVAILABLE`.
    #[must_use]
    pub fn recording_to(mut self, recorder: audit::Recorder) -> Self {
        self.recorder = Some(recorder);
        self
    }

    /// Queues the record of a denial the engine decided, unless the
    /// question was a probe. The answer never waits for the record: a
    /// full queue or a failure to write it is logged and counted by
    /// the recorder.
    pub(crate) fn note_denial(
        &self,
        principal: &Principal,
        asked: &Evaluation<'_>,
        actor: Option<&str>,
        decision: &Decision,
    ) {
        self.record_denial(
            principal,
            (asked.subject.id, asked.action, asked.resource.id),
            &Acting {
                bot: actor.map(str::to_owned),
                askers: Vec::new(),
            },
            &Self::deciding_policies(decision),
        );
    }

    /// The policies a decision rests on, as its record names them.
    pub(crate) fn deciding_policies(decision: &Decision) -> Vec<String> {
        let mut policies: Vec<String> = decision
            .reasons
            .iter()
            .map(|reason| match reason {
                Reason::Policy(policy) => policy.to_string(),
                Reason::Error { .. } => audit::FAULT.to_owned(),
            })
            .collect();
        policies.sort();
        policies.dedup();
        policies
    }

    /// Queues the record of a denial of `action` on `resource` to
    /// `subject`, and to the bot acting for it, naming the
    /// `policies` that decided it. A write refused for want of a role
    /// is one: no policy decided it, so it names none.
    pub(crate) fn record_denial(
        &self,
        principal: &Principal,
        (subject, action, resource): (&str, &str, &str),
        acting: &Acting,
        policies: &[String],
    ) {
        let Some(recorder) = &self.recorder else {
            return;
        };
        recorder.note(&audit::Denial {
            service: &principal.sub(),
            subject,
            action,
            resource,
            actor: acting.bot.as_deref(),
            askers: &acting.askers,
            policies,
        });
    }

    /// The manifests the engine decides under, which the HTTP binding
    /// reads a GRN's type through.
    pub(crate) fn manifests(&self) -> &manifest::Manifests {
        self.engine.manifests()
    }

    /// Joins the engine to its stores.
    pub fn new(engine: Engine, policies: P, entities: E) -> Self {
        Self {
            engine,
            readings: std::sync::Arc::default(),
            policies,
            entities,
            stores: None,
            recorder: None,
            actor_issuer: None,
            batched: Arc::new(Semaphore::new(BATCHED_QUESTIONS_AT_ONCE)),
            writes: Arc::new(Semaphore::new(WRITES_AT_ONCE)),
        }
    }

    /// The bot a question's actor names, or none where it names no
    /// actor. An actor is refused unless it is a bot named by its GRN
    /// and, where it names an issuer, that issuer is the one trusted.
    pub(crate) fn bot<'a>(
        &self,
        actor: Option<&'a proto::Actor>,
    ) -> Result<Option<&'a str>, ServiceError> {
        let Some(actor) = actor else {
            return Ok(None);
        };
        if actor.r#type != ACTOR_TYPE {
            return Err(ServiceError::Actor("its type is not bot"));
        }
        if !actor.iss.is_empty() && self.actor_issuer.as_deref() != Some(actor.iss.as_str()) {
            return Err(ServiceError::Actor("its iss is not the issuer trusted"));
        }
        if self.manifests().entity_type_of_grn(&actor.id).ok() != Some(BOT_TYPE) {
            return Err(ServiceError::Actor("its id is not a bot's GRN"));
        }
        Ok(Some(&actor.id))
    }

    /// The organization a question's subject is, where it is one: an
    /// `Iam::Org`, or for an outside service a caller named by an
    /// organization's GRN, which a token whose `sub` is an
    /// organization gives (ADR-0362 decision 1).
    fn organization_asking(&self, outside: bool, subject: EntityRef<'_>) -> Option<OrgGrn> {
        let named = subject.entity_type == ORG_TYPE
            || (outside && self.manifests().entity_type_of_grn(subject.id).ok() == Some(ORG_TYPE));
        named.then(|| OrgGrn::new(subject.id))
    }
}

impl<P: PolicySource + Sync, E: EntitySource + Sync> Service<P, E> {
    /// Answers one question: what both transports' single evaluation
    /// reaches.
    pub(crate) async fn evaluate_one(
        &self,
        principal: &Principal,
        request: &proto::EvaluateRequest,
    ) -> Result<proto::EvaluateResponse, ServiceError> {
        let question = Question {
            subject: request.subject.as_ref(),
            action: request.action.as_ref(),
            resource: request.resource.as_ref(),
            context: request.context.as_ref(),
            probe: request.probe,
            without_permits: request.without_permits,
            actor: request.actor.as_ref(),
            asked_before: &request.asked_before,
        };
        let posed = self.pose(&self.entities, principal, question).await?;
        self.answer(&self.policies, principal, posed).await
    }

    /// Refuses a question whose actor is not the subject's bot
    /// (ADR-0362 decision 4, ADR-0367 decision 3). A bot a member
    /// registered carries that member as its `owner` and is the
    /// subject's only where the subject is that member; a bot with no
    /// `owner` is its organization's own and is the subject's only
    /// where the subject is that organization. A bot the store does not
    /// hold is nobody's, so the question is refused.
    pub(crate) async fn check_owner(
        entities: &impl EntitySource,
        subject: &EntityRef<'_>,
        bot: &str,
    ) -> Result<(), ServiceError> {
        const NOT_OWNED: ServiceError = ServiceError::ActorNotSubjects;
        let acts_for = Self::acts_for(entities, subject, bot)
            .await?
            .ok_or(NOT_OWNED)?;
        if acts_for == (subject.entity_type.to_owned(), subject.id.to_owned()) {
            Ok(())
        } else {
            Err(NOT_OWNED)
        }
    }

    /// Whom the bot acts for, as type and id: its `owner`, or with none
    /// the organization it sits in. None where the store holds no such
    /// bot. `beside` is the other entity of the slice read.
    pub(crate) async fn acts_for(
        entities: &impl EntitySource,
        beside: &EntityRef<'_>,
        bot: &str,
    ) -> Result<Option<(String, String)>, ServiceError> {
        const NOT_OWNED: ServiceError = ServiceError::ActorNotSubjects;
        let uid = |entity| entity_uid(entity).map_err(|_| NOT_OWNED);
        let (bot_uid, beside_uid) = (uid(bot_named(bot))?, uid(*beside)?);
        let slice = entities
            .slice(&bot_uid, &beside_uid)
            .await
            .map_err(|cause| ServiceError::Decision(decision::Error::EntityRead(cause)))?;
        let Some(document) = slice
            .entities
            .get(&bot_uid)
            .and_then(|bot| bot.to_json_value().ok())
        else {
            return Ok(None);
        };
        let named = |attribute: &str| {
            let entity = document.pointer(&format!("/attrs/{attribute}/__entity"))?;
            Some((
                entity.get("type")?.as_str()?.to_owned(),
                entity.get("id")?.as_str()?.to_owned(),
            ))
        };
        Ok(named("owner").or_else(|| named("org")))
    }

    /// Reads every entity one question is decided on, and no policy.
    /// Where it names an actor it is asked twice, with the subject and
    /// with the bot as principal, and is allowed where both are
    /// (ADR-0362 decision 6); an organization asks only that way, and
    /// its own side is tenant isolation alone (ADR-0366).
    pub(crate) async fn pose<'a>(
        &self,
        entities: &(impl EntitySource + Sync),
        principal: &Principal,
        question: Question<'a>,
    ) -> Result<Posed<'a>, ServiceError> {
        let outside = principal.outside();
        let asked = in_scope(principal, &question)?;
        let bot = self.bot(question.actor)?;
        let asked = asked.acted(bot.is_some());
        // What a registered service asks names no entity this store
        // holds, so its bot is held to the registration alone.
        if let (Some(bot), None) = (bot, &outside) {
            Self::check_owner(entities, &asked.subject, bot).await?;
        }
        let owner = self.organization_asking(outside.is_some(), asked.subject);
        if owner.is_some() && bot.is_none() {
            return Err(ServiceError::Decision(
                decision::Error::PrincipalNotApplicable(
                    "an organization asks only for a bot, named as the actor".into(),
                ),
            ));
        }
        // What a registered service asks reads no store of entities:
        // the registration binds the organization, and the question
        // names the rest. The entities carry the GRNs the registration
        // gives them (ADR-0348 item 3), so a role link or a permit of
        // the organization can name them, and the bot is a caller of
        // the service named by its GRN.
        let named = outside.map(|registration| {
            (
                registration.caller_grn(asked.subject.id),
                registration.resource_grn(asked.resource.id),
                bot.map(|bot| registration.caller_grn(bot)),
            )
        });
        let evaluation = as_named(&asked, named.as_ref());
        let owner_side = match &owner {
            Some(org) => Side::Decided(
                self.decide_org_owner(entities, outside, &evaluation, org)
                    .await?,
            ),
            None => {
                let gathered = self.gather(entities, outside, &evaluation).await?;
                Side::Gathered(Box::new(self.as_asked_before(gathered, &question)?))
            }
        };
        let bot_side = match bot {
            Some(bot) => {
                let subject = match &named {
                    Some((_, _, Some(caller))) => EntityRef {
                        entity_type: evaluation.subject.entity_type,
                        id: caller,
                    },
                    _ => bot_named(bot),
                };
                let as_bot = Evaluation {
                    subject,
                    ..evaluation.clone()
                };
                let gathered = self.gather(entities, outside, &as_bot).await?;
                Some(self.as_asked_before(gathered, &question)?)
            }
            None => None,
        };
        Ok(Posed {
            probe: question.probe,
            without_permits: question.without_permits,
            asked,
            named,
            bot,
            owner_side,
            bot_side,
        })
    }

    /// `gathered` as the operation that asks it asked before, where
    /// its question says so.
    fn as_asked_before(
        &self,
        gathered: Gathered,
        question: &Question<'_>,
    ) -> Result<Gathered, ServiceError> {
        match question.action {
            Some(action) if !question.asked_before.is_empty() => {
                Ok(self
                    .engine
                    .asked_before(gathered, &action.name, question.asked_before)?)
            }
            _ => Ok(gathered),
        }
    }

    /// Answers one posed question against `policies`.
    async fn answer<Q: PolicySource + Sync>(
        &self,
        policies: &Q,
        principal: &Principal,
        posed: Posed<'_>,
    ) -> Result<proto::EvaluateResponse, ServiceError> {
        let decision = self.decide_posed(policies, &posed).await?;
        if decision.outcome == Outcome::Deny && !posed.probe {
            let evaluation = as_named(&posed.asked, posed.named.as_ref());
            self.note_denial(principal, &evaluation, posed.bot, &decision);
        }
        Ok(response(&decision))
    }

    /// What `policies` decide of one posed question.
    pub(crate) async fn decide_posed<Q: PolicySource + Sync>(
        &self,
        policies: &Q,
        posed: &Posed<'_>,
    ) -> Result<Decision, ServiceError> {
        let without_permits = posed.without_permits;
        let owner_side = match &posed.owner_side {
            Side::Decided(decision) => decision.clone(),
            Side::Gathered(gathered) => self.judge(policies, without_permits, gathered).await?,
        };
        Ok(match &posed.bot_side {
            Some(gathered) => {
                let bot_side = self.judge(policies, without_permits, gathered).await?;
                Decision::both(owner_side, bot_side)
            }
            None => owner_side,
        })
    }

    /// Decides one gathered evaluation, without the organization's
    /// permits where the question asks so.
    async fn judge<Q: PolicySource + Sync>(
        &self,
        policies: &Q,
        without_permits: bool,
        gathered: &Gathered,
    ) -> Result<Decision, ServiceError> {
        Ok(if without_permits {
            grant::judge_without_permits(&self.engine, policies, gathered).await?
        } else {
            self.engine.judge(policies, gathered).await?
        })
    }

    /// Reads the entities of one evaluation with its subject as
    /// principal: an outside service's from what its registration
    /// binds, and any other's from the store.
    async fn gather(
        &self,
        entities: &(impl EntitySource + Sync),
        outside: Option<&Registration>,
        evaluation: &Evaluation<'_>,
    ) -> Result<Gathered, ServiceError> {
        if let Some(registration) = outside {
            let slice = registration.slice(
                &self.engine,
                (evaluation.subject.entity_type, evaluation.subject.id),
                (evaluation.resource.entity_type, evaluation.resource.id),
            )?;
            return Ok(self.engine.gather(&Fixed::of(slice), evaluation).await?);
        }
        Ok(self.engine.gather(entities, evaluation).await?)
    }

    /// Decides an organization's own side of a question its bot asks,
    /// reading the resource's organization where [`Self::gather`]
    /// reads the rest.
    async fn decide_org_owner(
        &self,
        entities: &(impl EntitySource + Sync),
        outside: Option<&Registration>,
        evaluation: &Evaluation<'_>,
        org: &OrgGrn,
    ) -> Result<Decision, ServiceError> {
        if let Some(registration) = outside {
            let slice = registration.slice(
                &self.engine,
                (evaluation.subject.entity_type, evaluation.subject.id),
                (evaluation.resource.entity_type, evaluation.resource.id),
            )?;
            return Ok(self
                .engine
                .evaluate_org_owner(&Fixed::of(slice), org, evaluation.resource)
                .await?);
        }
        Ok(self
            .engine
            .evaluate_org_owner(entities, org, evaluation.resource)
            .await?)
    }

    /// Answers one entry of a batch, one refused as it was posed with
    /// that refusal.
    async fn answer_entry<Q: PolicySource + Sync>(
        &self,
        policies: &Q,
        principal: &Principal,
        posed: Result<Posed<'_>, proto::EvaluateResponse>,
    ) -> Result<proto::EvaluateResponse, ServiceError> {
        let posed = match posed {
            Ok(posed) => posed,
            Err(refusal) => return Ok(refusal),
        };
        let _permit = self.batched.acquire().await.ok();
        let answer = or_refused(self.answer(policies, principal, posed).await)?;
        Ok(answer.unwrap_or_else(|refusal| refusal))
    }

    /// The entities a question names, to be read ahead of it: none for
    /// what a registered service asks, which reads no store. One that
    /// names no entity is left to be refused as it is posed, and one the
    /// caller may not ask is refused before anything is read.
    fn named_by(
        &self,
        principal: &Principal,
        question: &Question<'_>,
    ) -> Result<Vec<EntityUid>, ServiceError> {
        let asked = match in_scope(principal, question) {
            Ok(asked) => asked,
            Err(refused @ ServiceError::OutOfScope(_)) => return Err(refused),
            Err(_) => return Ok(Vec::new()),
        };
        let (Ok(bot), None) = (self.bot(question.actor), principal.outside()) else {
            return Ok(Vec::new());
        };
        Ok([
            Some(asked.subject),
            Some(asked.resource),
            bot.map(bot_named),
        ]
        .into_iter()
        .flatten()
        .filter_map(|entity| entity_uid(entity).ok())
        .collect())
    }
}

impl<P: PolicySource + Sync, E: BatchSource + Sync> Service<P, E> {
    /// Answers a batch: every question's entities are read, at once,
    /// before any policy, so none is decided by policies older than its
    /// entities.
    pub(crate) async fn answer_batch(
        &self,
        principal: &Principal,
        request: &proto::EvaluationsRequest,
    ) -> Result<proto::EvaluationsResponse, ServiceError> {
        if request.evaluations.len() > MAX_EVALUATIONS {
            return Err(ServiceError::TooManyEvaluations {
                max: MAX_EVALUATIONS,
            });
        }
        // An empty list states one question, as AuthZEN's does: no
        // answers would read as nothing denied to a caller folding them.
        let questions = if request.evaluations.is_empty() {
            vec![Question::defaults_of(request)]
        } else {
            request
                .evaluations
                .iter()
                .map(|entry| Question::of_entry(request, entry))
                .collect()
        };
        let mut named = Vec::with_capacity(questions.len() * 2);
        for question in &questions {
            named.extend(self.named_by(principal, question)?);
        }
        let entities = {
            // Never closed, so this waits for a permit and does not fail.
            let _permit = self.batched.acquire().await.ok();
            self.entities
                .hold(&named)
                .await
                .map_err(|cause| ServiceError::Decision(decision::Error::EntityRead(cause)))?
        };
        // The first fault of the whole call in the order asked is the one
        // it answers, one of reading entities before one of reading
        // policies.
        let mut posed = Vec::with_capacity(questions.len());
        let mut questions = questions.into_iter().peekable();
        while questions.peek().is_some() {
            // Posing what was read waits for nothing, so a long batch
            // lets other calls have the thread, and takes its turn among
            // the other batches again.
            tokio::task::yield_now().await;
            let _permit = self.batched.acquire().await.ok();
            for question in questions.by_ref().take(POSED_AT_ONCE) {
                posed.push(or_refused(self.pose(&entities, principal, question).await)?);
            }
        }
        // What one question reads of the organization's policies answers
        // the rest of this batch, and no later one.
        let policies = OnePass::new(&self.policies);
        // Collected before they are streamed: a closure the stream held
        // would have to name the lifetime of every entry it borrows.
        let answering: Vec<_> = posed
            .into_iter()
            .map(|posed| self.answer_entry(&policies, principal, posed))
            .collect();
        let evaluations = stream::iter(answering)
            .buffered(QUESTIONS_AT_ONCE)
            .try_collect()
            .await?;
        Ok(proto::EvaluationsResponse { evaluations })
    }
}

impl<P, E: EntitySink> Service<P, E> {
    /// Writes a batch. A type the caller does not own, or an entity
    /// outside the organization a scoped caller is bound to, refuses
    /// all of it, being the caller's mistake rather than an entry's,
    /// and any other fault refuses its own entry.
    pub(crate) async fn apply_changes(
        &self,
        principal: &Principal,
        request: &proto::ApplyEntityChangesRequest,
    ) -> Result<proto::ApplyEntityChangesResponse, ServiceError> {
        if principal.outside().is_some() {
            return Err(ServiceError::OutOfScope("a write"));
        }
        if request.changes.len() > MAX_CHANGES {
            return Err(ServiceError::TooManyChanges { max: MAX_CHANGES });
        }
        let not_owned = request
            .changes
            .iter()
            .filter_map(|change| change.entity.as_ref())
            .find(|entity| {
                !principal
                    .caller()
                    .is_some_and(|caller| caller.owns(self.engine.manifests(), &entity.r#type))
            });
        if let Some(entity) = not_owned {
            return Err(ServiceError::NotOwned(entity.r#type.clone()));
        }
        if !request
            .changes
            .iter()
            .all(|change| within(principal, change))
        {
            return Err(ServiceError::OutOfScope("an entity"));
        }
        let mut changes = Vec::with_capacity(request.changes.len());
        let mut refusals = Vec::new();
        for (index, change) in request.changes.iter().enumerate() {
            match parse(&self.engine, change) {
                Ok(change) => changes.push(change),
                Err(fault) => {
                    tracing::info!(error = ?fault, index, "refused a change");
                    refusals.push(proto::EntityChangeRefusal {
                        index: count(index),
                        error: fault.to_string(),
                    });
                }
            }
        }
        let applied = self
            .entities
            .apply(&changes)
            .await
            .map_err(ServiceError::EntityWrite)?;
        Ok(proto::ApplyEntityChangesResponse {
            written: count(applied.written),
            dropped: count(applied.dropped),
            refusals,
        })
    }
}

/// What a question asks, refused where the caller may not ask it.
fn in_scope<'a>(
    principal: &Principal,
    question: &Question<'a>,
) -> Result<Evaluation<'a>, ServiceError> {
    let asked = question.evaluation(principal.outside().is_some())?;
    if principal.asks(asked.action, &asked.resource) {
        Ok(asked)
    } else {
        Err(ServiceError::OutOfScope("a question"))
    }
}

/// The bot a question's actor names.
pub(crate) fn bot_named(id: &str) -> EntityRef<'_> {
    EntityRef {
        entity_type: BOT_TYPE,
        id,
    }
}

/// A count the wire carries. `MAX_CHANGES` keeps it far below the limit
/// this saturates at.
fn count(value: usize) -> u32 {
    u32::try_from(value).unwrap_or(u32::MAX)
}

#[tonic::async_trait]
impl<P, E> PolicyService for Service<P, E>
where
    P: PolicySource + Send + Sync + 'static,
    E: BatchSource + EntitySink + Send + Sync + 'static,
{
    async fn evaluate(
        &self,
        request: Request<proto::EvaluateRequest>,
    ) -> Result<Response<proto::EvaluateResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let answer = self
            .evaluate_one(&principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(answer))
    }

    async fn evaluations(
        &self,
        request: Request<proto::EvaluationsRequest>,
    ) -> Result<Response<proto::EvaluationsResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let answers = self
            .answer_batch(&principal, &request.into_inner())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(answers))
    }

    async fn apply_entity_changes(
        &self,
        request: Request<proto::ApplyEntityChangesRequest>,
    ) -> Result<Response<proto::ApplyEntityChangesResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let applied = self
            .apply_changes(&principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(applied))
    }

    async fn record_carried(
        &self,
        request: Request<proto::RecordCarriedRequest>,
    ) -> Result<Response<proto::RecordCarriedResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::record_carried(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn check_membership_change(
        &self,
        request: Request<proto::CheckMembershipChangeRequest>,
    ) -> Result<Response<proto::CheckMembershipChangeResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::check_membership_change(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn create_policy(
        &self,
        request: Request<proto::CreatePolicyRequest>,
    ) -> Result<Response<proto::CreatePolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::create_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn check_policy(
        &self,
        request: Request<proto::CheckPolicyRequest>,
    ) -> Result<Response<proto::CheckPolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::check_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn append_policy_version(
        &self,
        request: Request<proto::AppendPolicyVersionRequest>,
    ) -> Result<Response<proto::AppendPolicyVersionResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::append_policy_version(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn activate_policy(
        &self,
        request: Request<proto::ActivatePolicyRequest>,
    ) -> Result<Response<proto::ActivatePolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::activate_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn roll_back_policy(
        &self,
        request: Request<proto::RollBackPolicyRequest>,
    ) -> Result<Response<proto::RollBackPolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::roll_back_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn rename_policy(
        &self,
        request: Request<proto::RenamePolicyRequest>,
    ) -> Result<Response<proto::RenamePolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::rename_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn undo_write(
        &self,
        request: Request<proto::UndoWriteRequest>,
    ) -> Result<Response<proto::UndoWriteResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::undo_write(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn deactivate_policy(
        &self,
        request: Request<proto::DeactivatePolicyRequest>,
    ) -> Result<Response<proto::DeactivatePolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::deactivate_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn test_permissions(
        &self,
        request: Request<proto::TestPermissionsRequest>,
    ) -> Result<Response<proto::TestPermissionsResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::test_permissions(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn delete_policy(
        &self,
        request: Request<proto::DeletePolicyRequest>,
    ) -> Result<Response<proto::DeletePolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::delete_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn purge_policies(
        &self,
        request: Request<proto::PurgePoliciesRequest>,
    ) -> Result<Response<proto::PurgePoliciesResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::purge_policies(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn get_policy(
        &self,
        request: Request<proto::GetPolicyRequest>,
    ) -> Result<Response<proto::GetPolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::get_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn list_policies(
        &self,
        request: Request<proto::ListPoliciesRequest>,
    ) -> Result<Response<proto::ListPoliciesResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::list_policies(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn any_policy_decides(
        &self,
        request: Request<proto::AnyPolicyDecidesRequest>,
    ) -> Result<Response<proto::AnyPolicyDecidesResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::any_policy_decides(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn policies_naming(
        &self,
        request: Request<proto::PoliciesNamingRequest>,
    ) -> Result<Response<proto::PoliciesNamingResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::policies_naming(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn try_policy(
        &self,
        request: Request<proto::TryPolicyRequest>,
    ) -> Result<Response<proto::TryPolicyResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let tried = Service::try_policy(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(tried))
    }

    async fn list_access(
        &self,
        request: Request<proto::ListAccessRequest>,
    ) -> Result<Response<proto::ListAccessResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::list_access(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn export_policies(
        &self,
        request: Request<proto::ExportPoliciesRequest>,
    ) -> Result<Response<proto::ExportPoliciesResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::export_policies(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn export_audit_records(
        &self,
        request: Request<proto::ExportAuditRecordsRequest>,
    ) -> Result<Response<proto::ExportAuditRecordsResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::export_audit_records(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }

    async fn list_audit_records(
        &self,
        request: Request<proto::ListAuditRecordsRequest>,
    ) -> Result<Response<proto::ListAuditRecordsResponse>, Status> {
        let principal = principal_of(&request).map_err(|e| to_status(&e))?;
        let done = Service::list_audit_records(self, &principal, request.get_ref())
            .await
            .map_err(|e| to_status(&e))?;
        Ok(Response::new(done))
    }
}

/// The caller the interceptor verified, which nothing else sets.
fn principal_of<T>(request: &Request<T>) -> Result<Principal, ServiceError> {
    request
        .extensions()
        .get::<Principal>()
        .cloned()
        .ok_or(ServiceError::Unauthenticated(Refusal::NoToken))
}

/// One question with each field resolved against the request's
/// defaults.
#[derive(Clone, Copy)]
pub(crate) struct Question<'a> {
    pub(crate) subject: Option<&'a proto::Subject>,
    pub(crate) action: Option<&'a proto::Action>,
    pub(crate) resource: Option<&'a proto::Resource>,
    pub(crate) context: Option<&'a prost_types::Struct>,
    /// Whether the caller states it is deciding what to show, so a
    /// denial is not recorded (ADR-0148 item 2).
    pub(crate) probe: bool,
    /// Whether the caller asks as a write decides, leaving the
    /// organization's `permit`s out (ADR-0175).
    pub(crate) without_permits: bool,
    /// The bot acting for the subject, where one does.
    pub(crate) actor: Option<&'a proto::Actor>,
    /// What the asking operation asked before the actions were divided,
    /// where it names it; empty where it does not.
    pub(crate) asked_before: &'a str,
}

impl<'a> Question<'a> {
    fn defaults_of(request: &'a proto::EvaluationsRequest) -> Self {
        Self {
            subject: request.subject.as_ref(),
            action: request.action.as_ref(),
            resource: request.resource.as_ref(),
            context: request.context.as_ref(),
            probe: request.probe,
            without_permits: request.without_permits,
            actor: request.actor.as_ref(),
            asked_before: "",
        }
    }

    fn of_entry(request: &'a proto::EvaluationsRequest, entry: &'a proto::Evaluation) -> Self {
        Self {
            subject: entry.subject.as_ref().or(request.subject.as_ref()),
            action: entry.action.as_ref().or(request.action.as_ref()),
            resource: entry.resource.as_ref().or(request.resource.as_ref()),
            context: entry.context.as_ref().or(request.context.as_ref()),
            probe: entry.probe.unwrap_or(request.probe),
            without_permits: entry.without_permits.unwrap_or(request.without_permits),
            actor: entry.actor.as_ref().or(request.actor.as_ref()),
            asked_before: "",
        }
    }

    fn evaluation(&self, outside: bool) -> Result<Evaluation<'a>, ServiceError> {
        let subject = self.subject.ok_or(ServiceError::Missing("subject"))?;
        let action = self.action.ok_or(ServiceError::Missing("action"))?;
        let resource = self.resource.ok_or(ServiceError::Missing("resource"))?;
        // An owner writes an entity through ApplyEntityChanges, so no
        // question carries one (ADR-0140).
        // An outside service describes the resource it asks about
        // (ADR-0125 of mvmd); no decision reads it.
        if !outside && holds_fields(resource.properties.as_ref()) {
            return Err(ServiceError::Grounds("resource properties"));
        }
        Ok(Evaluation {
            subject: EntityRef {
                entity_type: &subject.r#type,
                id: &subject.id,
            },
            action: &action.name,
            resource: EntityRef {
                entity_type: &resource.r#type,
                id: &resource.id,
            },
            context: self.context.map_or_else(|| json!({}), json_of_struct),
        })
    }
}

/// One question with every entity it is decided on, and no policy.
pub(crate) struct Posed<'a> {
    asked: Evaluation<'a>,
    named: Option<Names>,
    bot: Option<&'a str>,
    probe: bool,
    without_permits: bool,
    owner_side: Side,
    /// The question asked as the bot, where it names one.
    bot_side: Option<Gathered>,
}

/// The subject's side of a question: still to be judged, or decided
/// already where the subject is an organization, which no policy it
/// wrote decides.
enum Side {
    Gathered(Box<Gathered>),
    Decided(Decision),
}

/// The GRNs a registration gives what an outside service names: the
/// caller, the resource and the bot.
type Names = (String, String, Option<String>);

/// The evaluation as the entities name it.
fn as_named<'a>(asked: &Evaluation<'a>, named: Option<&'a Names>) -> Evaluation<'a> {
    let mut evaluation = asked.clone();
    if let Some((caller, resource, _)) = named {
        evaluation.subject.id = caller;
        evaluation.resource.id = resource;
    }
    evaluation
}

/// Turns a fault of the question's own into the answer that refuses its
/// entry of a batch, with the fault as its reason. Any other fault fails
/// the whole call.
fn or_refused<T>(
    outcome: Result<T, ServiceError>,
) -> Result<Result<T, proto::EvaluateResponse>, ServiceError> {
    match outcome {
        Ok(value) => Ok(Ok(value)),
        Err(error) if error.is_the_questions() => {
            tracing::info!(error = ?error, "refused an entry of a batch");
            Ok(Err(refused(&error)))
        }
        Err(error) => Err(error),
    }
}

/// The actions a bot does for a person, which the person is the
/// principal of only as its owner (ADR-0374 decision 4).
pub(crate) const ACTED_ACTIONS: [&str; 4] = [
    "iam:message.send",
    "iam:bot.tool-call",
    "iam:bot.site-reach",
    "iam:bot.secret-use",
];

/// An evaluation whose context says whether the question names an
/// actor, where its action declares so. The service alone says it: a
/// caller's own `acted` is overwritten.
trait Acted {
    fn acted(self, acted: bool) -> Self;
}

impl Acted for Evaluation<'_> {
    fn acted(mut self, acted: bool) -> Self {
        if ACTED_ACTIONS.contains(&self.action)
            && let Some(context) = self.context.as_object_mut()
        {
            context.insert("acted".to_owned(), json!(acted));
        }
        self
    }
}

fn holds_fields(fields: Option<&prost_types::Struct>) -> bool {
    fields.is_some_and(|fields| !fields.fields.is_empty())
}

/// A context as the JSON object the engine reads. The schema refuses a
/// key or a type its action does not declare.
fn json_of_struct(fields: &prost_types::Struct) -> serde_json::Value {
    serde_json::Value::Object(
        fields
            .fields
            .iter()
            .map(|(name, value)| (name.clone(), json_of_value(value)))
            .collect(),
    )
}

fn json_of_value(value: &prost_types::Value) -> serde_json::Value {
    use prost_types::value::Kind;
    match &value.kind {
        None | Some(Kind::NullValue(_)) => serde_json::Value::Null,
        Some(Kind::BoolValue(flag)) => json!(flag),
        Some(Kind::NumberValue(number)) => {
            // A whole number is an integer, as Cedar's `Long` reads it.
            if number.fract() == 0.0 && number.abs() < 9.0e15 {
                json!(*number as i64)
            } else {
                json!(number)
            }
        }
        Some(Kind::StringValue(text)) => json!(text),
        Some(Kind::ListValue(list)) => {
            serde_json::Value::Array(list.values.iter().map(json_of_value).collect())
        }
        Some(Kind::StructValue(fields)) => json_of_struct(fields),
    }
}

fn refused(error: &ServiceError) -> proto::EvaluateResponse {
    proto::EvaluateResponse {
        decision: false,
        context: Some(proto::DecisionContext {
            reasons: vec![proto::Reason {
                policy_id: String::new(),
                error: error.to_string(),
            }],
        }),
    }
}

fn response(decision: &Decision) -> proto::EvaluateResponse {
    proto::EvaluateResponse {
        decision: decision.outcome == Outcome::Allow,
        context: Some(proto::DecisionContext {
            reasons: decision.reasons.iter().map(reason).collect(),
        }),
    }
}

fn reason(reason: &Reason) -> proto::Reason {
    match reason {
        Reason::Policy(policy) => proto::Reason {
            policy_id: policy.to_string(),
            error: String::new(),
        },
        Reason::Error { policy, message } => proto::Reason {
            policy_id: policy.to_string(),
            error: message.clone(),
        },
    }
}
