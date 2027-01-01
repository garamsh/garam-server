use std::str::FromStr;

use cedar_policy::{
    Authorizer, Context, Effect, Entities, EntityId, EntityTypeName, EntityUid, EvalResult, Policy,
    PolicyId, PolicySet, Request, RequestValidationError, Schema, ValidationError, ValidationMode,
    Validator,
};
use manifest::Manifests;

use crate::decision::{Decision, Outcome, Reason};
use crate::divided;
use crate::entity_source::{EntitySlice, EntitySource};
use crate::error::{Cause, Error};
use crate::policy_source::{OrgGrn, PolicySource};
use crate::role_link::RoleLink;
use crate::system_tier;

/// The entity types whose reach is a system policy's alone: a hosted
/// operator.
const NO_PERMIT: [&str; 1] = ["Iam::Operator"];

/// The action that sends, the one a send across organizations is
/// asked as (ADR-0147).
const MESSAGE_SEND: &str = "iam:message.send";

/// The system policy whose rule an organization's side of a bot's
/// question is: a principal reaches only its own organization.
const TENANT_ISOLATION: &str = "tenant-isolation";

/// The system policy that denies a person who names no bot.
const USER_ACTS_THROUGH_A_BOT: &str = "user-acts-through-a-bot";

/// An entity as a caller names it.
#[derive(Debug, Clone, Copy)]
pub struct EntityRef<'a> {
    /// An entity type of the schema, qualified: `Iam::Org`.
    pub entity_type: &'a str,
    /// The entity's GRN.
    pub id: &'a str,
}

/// One question, as a caller asks it.
#[derive(Debug, Clone)]
pub struct Evaluation<'a> {
    /// Who asks.
    pub subject: EntityRef<'a>,
    /// An action of a manifest, `<service>:<action>`.
    pub action: &'a str,
    /// What the action is asked of.
    pub resource: EntityRef<'a>,
    /// The request's context, a JSON object the schema constrains.
    pub context: serde_json::Value,
}

/// The system tier joined with one organization's policies. Only
/// [`Engine::compose`] and [`Engine::compose_for`] make one, so no
/// decision omits the system tier.
#[derive(Debug, Clone)]
pub struct Policies {
    /// With the versions stored since the actions were divided.
    set: PolicySet,
    /// With those stored before, where there are any.
    earlier: Option<PolicySet>,
    /// Both, for a question asked by one action.
    all: PolicySet,
}

impl Policies {
    /// The composed set, as Cedar's analysis reads it.
    pub fn policy_set(&self) -> &PolicySet {
        &self.all
    }
}

/// One question and the entities it is decided on, with no policy read
/// yet. [`Engine::judge`] takes only this, so no decision's policies are
/// read before its entities: the platform delivers a page's `forbid`
/// before the page, and whoever reads the page then reads the `forbid`.
#[derive(Debug)]
pub struct Gathered {
    request: Request,
    /// The same question by the action its operation asked before the
    /// actions were divided, where it asked another.
    before: Option<Request>,
    principal: EntityUid,
    slice: EntitySlice,
    sender: Option<OrgGrn>,
}

/// Holds the schema and the system tier, and decides.
#[derive(Debug, Clone)]
pub struct Engine {
    manifests: Manifests,
    schema: Schema,
    system_tier: PolicySet,
}

impl Engine {
    /// Loads the embedded manifests, merged into one schema, and the
    /// system tier.
    pub fn load() -> Result<Self, Error> {
        let manifests = Manifests::load().map_err(|error| Error::Schema(error.into()))?;
        let schema = manifests.schema().clone();
        let system_tier = system_tier::load(&schema)?;
        Ok(Self {
            manifests,
            schema,
            system_tier,
        })
    }

    /// The manifests the schema was merged from, which keep what the
    /// merged schema drops: each service's name and its annotations.
    pub fn manifests(&self) -> &Manifests {
        &self.manifests
    }

    /// The vocabulary a decision can name.
    pub fn schema(&self) -> &Schema {
        &self.schema
    }

    /// Whether a person takes `action` only as the owner a bot acts
    /// for: whether the system tier denies a person who names none,
    /// whatever roles and permits say.
    pub fn only_through_a_bot(&self, action: &str) -> bool {
        let some = |entity_type| {
            entity_uid(EntityRef {
                entity_type,
                id: "any",
            })
        };
        let (Ok(user), Ok(bot), Ok(action)) = (
            some("Iam::User"),
            some("Iam::Bot"),
            self.manifests.action(action),
        ) else {
            return false;
        };
        let Ok(request) = Request::new(user, action, bot, Context::empty(), None) else {
            return false;
        };
        Authorizer::new()
            .is_authorized(&request, &self.system_tier, &Entities::empty())
            .diagnostics()
            .reason()
            .any(|policy| AsRef::<str>::as_ref(policy) == USER_ACTS_THROUGH_A_BOT)
    }

    /// Parses a question, refusing what the schema does not name.
    pub fn request(&self, evaluation: &Evaluation<'_>) -> Result<Request, Error> {
        let refused = |error: Box<dyn std::error::Error + Send + Sync>| Error::Evaluation(error);
        let principal = entity_uid(evaluation.subject).map_err(refused)?;
        let resource = entity_uid(evaluation.resource).map_err(refused)?;
        let action = self
            .manifests
            .action(evaluation.action)
            .map_err(|error| refused(error.into()))?;
        let context = Context::from_json_value(evaluation.context.clone(), None)
            .map_err(|error| refused(error.into()))?;
        Request::new(principal, action, resource, context, Some(&self.schema)).map_err(|error| {
            match error {
                RequestValidationError::InvalidPrincipalType(_) => {
                    Error::PrincipalNotApplicable(error.into())
                }
                _ => refused(error.into()),
            }
        })
    }

    /// Parses entities from Cedar's JSON format, refusing a type, an
    /// attribute or a parent the schema does not declare.
    pub fn entities(&self, json: serde_json::Value) -> Result<Entities, Error> {
        Entities::from_json_value(json, Some(&self.schema))
            .map_err(|error| Error::Entities(error.into()))
    }

    /// Joins an organization's role links and its own policies, the
    /// guardrails and permits it wrote, to the system tier.
    pub fn compose(&self, links: &[RoleLink], own: &[Policy]) -> Result<Policies, Error> {
        self.compose_since(links, own, &[])
    }

    /// [`Engine::compose`] where `earlier` are the organization's
    /// versions stored before the actions were divided.
    fn compose_since(
        &self,
        links: &[RoleLink],
        own: &[Policy],
        earlier: &[Policy],
    ) -> Result<Policies, Error> {
        let mut policies = self.system_tier.clone();
        for link in links {
            let template = link.check_scope()?;
            policies
                .link(template, link.id.clone(), link.slots())
                .map_err(|error| Error::Composition {
                    policy: link.id.to_string(),
                    source: error.into(),
                })?;
        }
        let add = |set: &mut PolicySet, own: &[Policy]| {
            own.iter().try_for_each(|policy| {
                set.add(policy.clone()).map_err(|error| Error::Composition {
                    policy: policy.id().to_string(),
                    source: error.into(),
                })
            })
        };
        let before = if earlier.is_empty() {
            None
        } else {
            let mut set = policies.clone();
            add(&mut set, earlier)?;
            Some(set)
        };
        add(&mut policies, own)?;
        let mut all = policies.clone();
        let only_earlier: Vec<Policy> = earlier
            .iter()
            .filter(|policy| !own.iter().any(|since| since.id() == policy.id()))
            .cloned()
            .collect();
        add(&mut all, &only_earlier)?;
        Ok(Policies {
            set: policies,
            earlier: before,
            all,
        })
    }

    /// Whether no organization `permit` reaches this principal.
    pub(crate) fn holds_no_permit(principal: &EntityUid) -> bool {
        NO_PERMIT.contains(&principal.type_name().to_string().as_str())
    }

    /// Composes for one principal. No organization `permit` reaches an
    /// `Iam::Operator`, whose reach is its delegation alone (ADR-0146
    /// §A hosted operator's delegation), so its composition holds the
    /// organization's `forbid`s and no `permit`, whatever the text of a
    /// `permit` says.
    pub fn compose_for(
        &self,
        principal: &EntityUid,
        links: &[RoleLink],
        own: &[Policy],
    ) -> Result<Policies, Error> {
        self.compose_for_since(principal, links, own, &[])
    }

    /// [`Engine::compose_for`] with the versions stored before the
    /// actions were divided apart.
    pub(crate) fn compose_for_since(
        &self,
        principal: &EntityUid,
        links: &[RoleLink],
        own: &[Policy],
        earlier: &[Policy],
    ) -> Result<Policies, Error> {
        if !Self::holds_no_permit(principal) {
            return self.compose_since(links, own, earlier);
        }
        let forbids = |policies: &[Policy]| -> Vec<Policy> {
            policies
                .iter()
                .filter(|policy| policy.effect() == Effect::Forbid)
                .cloned()
                .collect()
        };
        self.compose_since(links, &forbids(own), &forbids(earlier))
    }

    /// Refuses what the schema does not admit, with the checks a
    /// composition makes. A write runs this before it stores anything.
    pub fn validate(&self, links: &[RoleLink], own: &[Policy]) -> Result<(), Error> {
        let policies = self.compose(links, own)?;
        let validation =
            Validator::new(self.schema.clone()).validate(&policies.all, ValidationMode::Strict);
        if validation.validation_passed() {
            return Ok(());
        }
        let errors: Vec<String> = validation
            .validation_errors()
            .map(ToString::to_string)
            .collect();
        Err(Error::Validation(errors.join("; ")))
    }

    /// Each fault [`Engine::validate`] refuses `own` for, with its
    /// place in the policy's text.
    pub fn faults(&self, own: &Policy) -> Result<Vec<ValidationError>, Error> {
        let policies = self.compose(&[], std::slice::from_ref(own))?;
        let validation =
            Validator::new(self.schema.clone()).validate(&policies.all, ValidationMode::Strict);
        Ok(validation.validation_errors().cloned().collect())
    }

    /// Reads what a question needs from the service's own stores and
    /// decides it. No policy reaches a resource the store does not
    /// hold, and the system tier denies it.
    pub async fn evaluate<P: PolicySource + Sync, E: EntitySource>(
        &self,
        policies: &P,
        entities: &E,
        evaluation: &Evaluation<'_>,
    ) -> Result<Decision, Error> {
        let gathered = self.gather(entities, evaluation).await?;
        self.judge(policies, &gathered).await
    }

    /// Reads the entities a question is decided on.
    pub async fn gather<E: EntitySource>(
        &self,
        entities: &E,
        evaluation: &Evaluation<'_>,
    ) -> Result<Gathered, Error> {
        let request = self.request(evaluation)?;
        let (Some(principal), Some(resource)) = (request.principal(), request.resource()) else {
            return Err(Error::Evaluation("a concrete entity is required".into()));
        };
        let slice = entities
            .slice(principal, resource)
            .await
            .map_err(Error::EntityRead)?;
        let sender = self.sender_org(&request, &slice);
        let resource_type = resource.type_name().to_string();
        let gathered = Gathered {
            principal: principal.clone(),
            request,
            before: None,
            slice,
            sender,
        };
        match divided::before(evaluation.action, &resource_type) {
            Some(action) => self.ask_before(gathered, action),
            None => Ok(gathered),
        }
    }

    /// Names what the operation asking `gathered` asked before the
    /// actions were divided, so that a version stored before answers
    /// it as it did.
    pub fn asked_before(
        &self,
        gathered: Gathered,
        part: &str,
        action: &str,
    ) -> Result<Gathered, Error> {
        if !divided::asked_beside(part, action) {
            return Err(Error::Evaluation(
                format!("no operation asking {part} asked {action} before").into(),
            ));
        }
        self.ask_before(gathered, action)
    }

    fn ask_before(&self, mut gathered: Gathered, action: &str) -> Result<Gathered, Error> {
        let refused = |error: Box<dyn std::error::Error + Send + Sync>| Error::Evaluation(error);
        let action = self
            .manifests
            .action(action)
            .map_err(|error| refused(error.into()))?;
        let request = &gathered.request;
        let (Some(principal), Some(resource), Some(context)) =
            (request.principal(), request.resource(), request.context())
        else {
            return Err(Error::Evaluation("a concrete entity is required".into()));
        };
        // Unvalidated: the earlier action may not have applied to the
        // kind of thing the operation names now.
        let before = Request::new(
            principal.clone(),
            action,
            resource.clone(),
            context.clone(),
            None,
        )
        .map_err(|error| refused(error.into()))?;
        gathered.before = Some(before);
        Ok(gathered)
    }

    /// Reads the policies of a gathered question and decides it. Policies
    /// shared by several questions are read after the last is gathered.
    pub async fn judge<P: PolicySource + Sync>(
        &self,
        policies: &P,
        gathered: &Gathered,
    ) -> Result<Decision, Error> {
        let Gathered {
            request,
            before,
            principal,
            slice,
            sender,
        } = gathered;
        let composed = policies
            .composed(self, principal, slice.org.as_ref(), sender.as_ref())
            .await?;
        let ask = |request: &Request, set: &PolicySet| {
            Decision::from_response(&Authorizer::new().is_authorized(request, set, &slice.entities))
        };
        Ok(match (before, &composed.earlier) {
            (Some(before), Some(earlier)) => {
                Decision::either(ask(before, earlier), ask(request, &composed.set))
            }
            _ => self.decide(request, &composed, &slice.entities),
        })
    }

    /// Decides an organization's side of a question its bot asks: it is
    /// permitted what lies inside it, and nothing else, which is tenant
    /// isolation alone (ADR-0362 decision 6, ADR-0366). No permit is
    /// read, so the bot's side is what limits the bot; a resource the
    /// store does not hold lies inside no organization.
    pub async fn evaluate_org_owner<E: EntitySource>(
        &self,
        entities: &E,
        owner: &OrgGrn,
        resource: EntityRef<'_>,
    ) -> Result<Decision, Error> {
        let refused = |error: Box<dyn std::error::Error + Send + Sync>| Error::Evaluation(error);
        let principal = entity_uid(EntityRef {
            entity_type: "Iam::Org",
            id: owner.as_str(),
        })
        .map_err(refused)?;
        let resource = entity_uid(resource).map_err(refused)?;
        let slice = entities
            .slice(&principal, &resource)
            .await
            .map_err(Error::EntityRead)?;
        if slice.org.as_ref() == Some(owner) {
            return Ok(Decision {
                outcome: Outcome::Allow,
                reasons: Vec::new(),
            });
        }
        Ok(Decision {
            outcome: Outcome::Deny,
            reasons: vec![Reason::Policy(PolicyId::new(TENANT_ISOLATION))],
        })
    }

    /// The sender's organization, where the request is a send across
    /// organizations: its guardrails are read too, its `forbid`s alone
    /// (ADR-0147 item 4). Any other request reads the resource's
    /// organization only.
    fn sender_org(&self, request: &Request, slice: &EntitySlice) -> Option<OrgGrn> {
        let send = self.manifests.action(MESSAGE_SEND).ok()?;
        if request.action() != Some(&send) {
            return None;
        }
        let sender = slice.entities.get(request.principal()?)?;
        let Ok(EvalResult::EntityUid(org)) = sender.attr("org")? else {
            return None;
        };
        let org = OrgGrn::new(org.id().unescaped());
        (slice.org.as_ref()? != &org).then_some(org)
    }

    /// Decides one request, failing closed on any evaluation error.
    pub fn decide(&self, request: &Request, policies: &Policies, entities: &Entities) -> Decision {
        let response = Authorizer::new().is_authorized(request, &policies.all, entities);
        Decision::from_response(&response)
    }
}

/// Refuses a NUL as the caller's mistake: no store can hold one, so it
/// would otherwise surface as the store failing.
pub fn entity_uid(entity: EntityRef<'_>) -> Result<EntityUid, Cause> {
    if entity.id.contains('\0') {
        return Err("an entity id holds a NUL".into());
    }
    Ok(EntityUid::from_type_name_and_id(
        EntityTypeName::from_str(entity.entity_type)?,
        EntityId::new(entity.id),
    ))
}
