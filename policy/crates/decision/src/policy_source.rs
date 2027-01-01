use std::collections::{HashMap, HashSet};
use std::fmt;
use std::future::Future;
use std::sync::{Arc, Mutex, PoisonError};

use cedar_policy::{EntityUid, Policy, PolicyId};
use tokio::sync::OnceCell;

use crate::engine::{Engine, Policies};
use crate::error::{Cause, Error};
use crate::role_link::RoleLink;

/// What an organization's GRN begins with: organizations are owned by
/// `root` (ADR-0142).
const ORG_PREFIX: &str = "grn:root/iam/org/";

/// An organization's GRN, the key its policies are held under.
#[derive(Debug, Clone, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct OrgGrn(String);

impl OrgGrn {
    /// Wraps a GRN read from an `Org` entity's identifier.
    pub fn new(grn: impl Into<String>) -> Self {
        Self(grn.into())
    }

    /// The organization of this name, `grn:root/iam/org/<slug>`.
    pub fn named(slug: &str) -> Self {
        Self(format!("{ORG_PREFIX}{slug}"))
    }

    /// The organization an entity is of: itself for an `Org` and its
    /// `OrgMembers`, else the one its GRN names first. A user is
    /// nobody's, and `None` as an entity with no such GRN is.
    pub fn of(entity: &EntityUid) -> Option<Self> {
        let id = entity.id().unescaped();
        match entity.type_name().to_string().as_str() {
            "Iam::Org" | "Iam::OrgMembers" => Some(Self::new(id)),
            "Iam::User" => None,
            _ => {
                let (slug, _) = id.strip_prefix("grn:")?.split_once('/')?;
                (!slug.is_empty()).then(|| Self::named(slug))
            }
        }
    }

    /// The GRN.
    pub fn as_str(&self) -> &str {
        &self.0
    }

    /// The organization's name: what follows `grn:root/iam/org/` in its
    /// GRN, and the organization every GRN beneath it names first
    /// (ADR-0142).
    pub fn slug(&self) -> &str {
        self.0.strip_prefix(ORG_PREFIX).unwrap_or_default()
    }

    /// What follows `grn:<org>/` in a GRN this organization owns, or
    /// `None` for a GRN it does not. An organization with no name owns
    /// nothing.
    fn beneath<'a>(&self, grn: &'a str) -> Option<&'a str> {
        let slug = self.slug();
        let rest = grn.strip_prefix("grn:")?.strip_prefix(slug)?;
        rest.strip_prefix('/').filter(|_| !slug.is_empty())
    }

    /// Whether this GRN is one this organization owns: it names the
    /// organization first. The rest is the caller's.
    pub fn owns_grn(&self, grn: &str) -> bool {
        self.beneath(grn).is_some()
    }

    /// Whether the GRN is a policy of this organization, the one form a
    /// policy takes: `grn:<org>/iam/policy/<id>`, whose id is one
    /// segment. This also keeps a policy's id from the system tier's:
    /// those hold no segments.
    pub fn owns_policy(&self, grn: &str) -> bool {
        self.beneath(grn)
            .and_then(|rest| rest.strip_prefix("iam/policy/"))
            .is_some_and(|id| !id.is_empty() && !id.contains(['/', '#']))
    }

    /// Whether the entity is this organization's. A user is nobody's:
    /// it may belong to several organizations, and tenant isolation
    /// decides each (ADR-0137).
    pub fn owns(&self, entity: &EntityUid) -> bool {
        entity.type_name().to_string() == "Iam::User" || self.names(entity)
    }

    /// Whether the entity's GRN names this organization, as the
    /// organization's own `Org` and `OrgMembers` do. A user's GRN names
    /// the organization that wrote it, which [`OrgGrn::owns`] leaves
    /// out.
    pub fn names(&self, entity: &EntityUid) -> bool {
        let id = entity.id().unescaped();
        match entity.type_name().to_string().as_str() {
            "Iam::Org" | "Iam::OrgMembers" => id == self.0,
            _ => self.owns_grn(id),
        }
    }
}

impl fmt::Display for OrgGrn {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.0)
    }
}

/// The active policies of one organization.
#[derive(Debug, Clone, Default)]
pub struct OrgPolicies {
    /// Its role assignments.
    pub links: Vec<RoleLink>,
    /// Its `forbid` guardrails.
    pub guardrails: Vec<Policy>,
    /// Its `permit` policies (ADR-0144).
    pub permits: Vec<Policy>,
    /// Which of those were stored before the actions were divided
    /// (ADR-0473 decision 18).
    pub earlier: HashSet<PolicyId>,
    /// Which of the earlier ones are asked by the action of today as
    /// well: those that name a part and cannot be read as one stored
    /// since.
    pub both: HashSet<PolicyId>,
}

/// Reads an organization's active policies.
pub trait PolicySource: Sync {
    /// The policies a decision on this organization composes.
    fn active(&self, org: &OrgGrn) -> impl Future<Output = Result<OrgPolicies, Cause>> + Send;

    /// What a decision is made against: the system tier, `org`'s
    /// policies and, of a send across organizations, the guardrails of
    /// `sender`.
    fn composed(
        &self,
        engine: &Engine,
        principal: &EntityUid,
        org: Option<&OrgGrn>,
        sender: Option<&OrgGrn>,
    ) -> impl Future<Output = Result<Arc<Policies>, Error>> + Send {
        async move {
            let own = match org {
                Some(org) => self.active(org).await.map_err(Error::PolicyRead)?,
                None => OrgPolicies::default(),
            };
            let from = match sender {
                Some(sender) => self.active(sender).await.map_err(Error::PolicyRead)?,
                None => OrgPolicies::default(),
            };
            assemble(engine, principal, own, sender, from)
        }
    }
}

impl<P: PolicySource> PolicySource for &P {
    fn active(&self, org: &OrgGrn) -> impl Future<Output = Result<OrgPolicies, Cause>> + Send {
        (**self).active(org)
    }

    fn composed(
        &self,
        engine: &Engine,
        principal: &EntityUid,
        org: Option<&OrgGrn>,
        sender: Option<&OrgGrn>,
    ) -> impl Future<Output = Result<Arc<Policies>, Error>> + Send {
        (**self).composed(engine, principal, org, sender)
    }
}

/// Joins what was read of the organization, and the guardrails of the
/// sender's, to the system tier.
fn assemble(
    engine: &Engine,
    principal: &EntityUid,
    own: OrgPolicies,
    sender: Option<&OrgGrn>,
    from: OrgPolicies,
) -> Result<Arc<Policies>, Error> {
    // Named by the organization they came from: two organizations choose
    // ids alone, and a shared id would fail the composition.
    let mut earlier_ids = own.earlier;
    let mut both_ids = own.both;
    let sender_guardrails: Vec<Policy> = match sender {
        Some(sender) => from
            .guardrails
            .into_iter()
            .map(|guardrail| {
                let id = PolicyId::new(format!("{sender}/{}", guardrail.id()));
                if from.earlier.contains(guardrail.id()) {
                    earlier_ids.insert(id.clone());
                }
                if from.both.contains(guardrail.id()) {
                    both_ids.insert(id.clone());
                }
                guardrail.new_id(id)
            })
            .collect(),
        None => Vec::new(),
    };
    let all = [
        own.guardrails.as_slice(),
        own.permits.as_slice(),
        sender_guardrails.as_slice(),
    ]
    .concat();
    let of = |wanted: &dyn Fn(&PolicyId) -> bool| -> Vec<Policy> {
        all.iter()
            .filter(|policy| wanted(policy.id()))
            .cloned()
            .collect()
    };
    let earlier = of(&|id| earlier_ids.contains(id));
    let since = of(&|id| !earlier_ids.contains(id) || both_ids.contains(id));
    engine
        .compose_for_since(principal, &own.links, &since, &earlier)
        .map(Arc::new)
}

/// The values one request has read, each read once however many of its
/// questions want it at once. A read that fails is not kept.
struct Read<K, V>(Mutex<HashMap<K, Arc<OnceCell<V>>>>);

impl Read<OrgGrn, OrgPolicies> {
    /// `org`'s policies, read from `source` where the request has not yet,
    /// and none for no organization.
    async fn held<P: PolicySource>(
        &self,
        source: &P,
        org: Option<&OrgGrn>,
    ) -> Result<OrgPolicies, Error> {
        let Some(org) = org else {
            return Ok(OrgPolicies::default());
        };
        self.cell(org.clone())
            .get_or_try_init(|| source.active(org))
            .await
            .cloned()
            .map_err(Error::PolicyRead)
    }
}

impl<K: std::hash::Hash + Eq, V: Clone> Read<K, V> {
    fn cell(&self, key: K) -> Arc<OnceCell<V>> {
        let mut held = self.0.lock().unwrap_or_else(PoisonError::into_inner);
        Arc::clone(held.entry(key).or_default())
    }
}

/// The policies of one request: what its first question of an
/// organization read answers the rest. It lives no longer than the
/// request, so the next one reads every write answered since. It is made
/// once every question of the request is gathered: one gathered later
/// could hold entities newer than these policies.
pub struct OnePass<P> {
    source: P,
    active: Read<OrgGrn, OrgPolicies>,
    composed: Read<(Option<OrgGrn>, Option<OrgGrn>, bool), Arc<Policies>>,
}

impl<P> OnePass<P> {
    /// Reads from `source`.
    pub fn new(source: P) -> Self {
        Self {
            source,
            active: Read(Mutex::default()),
            composed: Read(Mutex::default()),
        }
    }
}

impl<P: PolicySource> PolicySource for OnePass<P> {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        let cell = self.active.cell(org.clone());
        cell.get_or_try_init(|| self.source.active(org))
            .await
            .cloned()
    }

    async fn composed(
        &self,
        engine: &Engine,
        principal: &EntityUid,
        org: Option<&OrgGrn>,
        sender: Option<&OrgGrn>,
    ) -> Result<Arc<Policies>, Error> {
        let key = (
            org.cloned(),
            sender.cloned(),
            Engine::holds_no_permit(principal),
        );
        self.composed
            .cell(key)
            .get_or_try_init(|| async {
                let own = Read::held(&self.active, &self.source, org).await?;
                let from = Read::held(&self.active, &self.source, sender).await?;
                assemble(engine, principal, own, sender, from)
            })
            .await
            .cloned()
    }
}
