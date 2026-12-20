//! Outside services (ADR-0348): services garam does not run that ask
//! this one for decisions, such as mvmd's node agents. Each is
//! registered by the `sub` its token carries, which the issuer
//! signs for an OIDC client-credentials grant, and is bound to one
//! service of the manifests, one organization and the namespaces of
//! that organization's resources.

use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;

use decision::{Engine, EntitySlice, OrgGrn};
use manifest::{Manifests, is_slug};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::caller::{Caller, Principal};

/// One registration, as the file states it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Registration {
    /// The `sub` of the token the service presents.
    sub: String,
    /// The manifest service it asks about, `sandbox`.
    service: String,
    /// The slug of the organization it belongs to.
    org: String,
    /// The namespaces of that organization's resources, the first
    /// segment of a resource's id.
    namespaces: Vec<String>,
}

/// Why the registrations do not load.
#[derive(Debug, thiserror::Error)]
pub enum RegistryError {
    /// The file is not readable.
    #[error("the registrations cannot be read: {0}")]
    Read(#[source] std::io::Error),
    /// The manifests do not load.
    #[error("the manifests do not load: {0}")]
    Manifests(#[source] manifest::Error),
    /// The file is not a JSON list of registrations.
    #[error("the registrations are not a JSON list of {{sub, service, org, namespaces}}: {0}")]
    Shape(#[source] serde_json::Error),
    /// A registration breaks a rule.
    #[error("registration {sub:?}: {why}")]
    Rule {
        /// The `sub` it names.
        sub: String,
        /// The rule.
        why: &'static str,
    },
}

impl Registration {
    /// The `sub` the service presents.
    pub fn sub(&self) -> &str {
        &self.sub
    }

    /// The organization the service belongs to.
    pub fn org(&self) -> OrgGrn {
        OrgGrn::named(&self.org)
    }

    /// The manifest service it asks about.
    pub fn service(&self) -> &str {
        &self.service
    }

    /// Whether a resource id is one of this organization's: exactly
    /// `<namespace>/<name>` with a registered namespace.
    pub fn admits(&self, resource_id: &str) -> bool {
        resource_id
            .split_once('/')
            .is_some_and(|(namespace, name)| {
                !name.is_empty()
                    && !name.contains('/')
                    && self.namespaces.iter().any(|own| own == namespace)
            })
    }

    /// The GRN the service's caller of this name is known by in the
    /// organization: `grn:<org>/<service>/caller/<name>`, the name
    /// escaped to what a GRN segment holds.
    pub fn caller_grn(&self, name: &str) -> String {
        format!("grn:{}/{}/caller/{}", self.org, self.service, segment(name))
    }

    /// The GRN of a resource, `<namespace>/<name>` of the question:
    /// `grn:<org>/<service>/sandbox/<namespace>.<name>`.
    pub fn resource_grn(&self, id: &str) -> String {
        let (namespace, name) = id.split_once('/').unwrap_or((id, ""));
        format!(
            "grn:{}/{}/sandbox/{}.{}",
            self.org,
            self.service,
            segment(namespace),
            segment(name)
        )
    }

    /// The entities a question of this service reads: its organization
    /// with its members, the subject among them, and the resource in
    /// the organization. A caller of the service is named by the
    /// service alone, and nothing is stored of it, so what a decision
    /// reads is what the registration binds.
    pub fn slice(
        &self,
        engine: &Engine,
        subject: (&str, &str),
        resource: (&str, &str),
    ) -> Result<EntitySlice, decision::Error> {
        let org = self.org();
        let org_ref = json!({"__entity": {"type": "Iam::Org", "id": org.as_str()}});
        let entity = |(kind, id): (&str, &str), parents: Value| json!({"uid": {"type": kind, "id": id}, "attrs": {"org": org_ref}, "parents": parents});
        let members = json!({"type": "Iam::OrgMembers", "id": org.as_str()});
        let in_org = json!({"type": "Iam::Org", "id": org.as_str()});
        let entities = engine.entities(json!([
            {"uid": members, "attrs": {}, "parents": []},
            {
                "uid": in_org,
                "attrs": {"org": org_ref, "members": {"__entity": members}},
                "parents": [],
            },
            entity(subject, json!([members])),
            entity(resource, json!([in_org])),
        ]))?;
        Ok(EntitySlice {
            entities,
            org: Some(org),
        })
    }
}

/// A name as one GRN segment: a lowercase letter, a digit or `-` stands
/// for itself and every other byte for `_` and its two hex digits, so
/// two names never share a segment.
fn segment(name: &str) -> String {
    name.bytes().fold(String::new(), |mut out, byte| {
        if byte.is_ascii_lowercase() || byte.is_ascii_digit() || byte == b'-' {
            out.push(char::from(byte));
        } else {
            out.push_str(&format!("_{byte:02x}"));
        }
        out
    })
}

/// The registered outside services, by `sub`.
#[derive(Debug, Clone, Default)]
pub struct Registry {
    by_sub: Arc<BTreeMap<String, Arc<Registration>>>,
}

impl Registry {
    /// No outside service: the closed list of callers is all there is.
    pub fn none() -> Self {
        Self::default()
    }

    /// Reads the registrations in `path` against the embedded
    /// manifests.
    pub fn from_file(path: &std::path::Path) -> Result<Self, RegistryError> {
        Self::from_json(&std::fs::read(path).map_err(RegistryError::Read)?)
    }

    /// Reads registrations stated as JSON against the embedded
    /// manifests.
    pub fn from_json(raw: &[u8]) -> Result<Self, RegistryError> {
        let manifests = Manifests::load().map_err(RegistryError::Manifests)?;
        Self::parse(raw, &manifests)
    }

    /// Reads the registrations, refusing one the manifests or the
    /// closed list of callers contradict, so a deployment learns at
    /// start what a request would otherwise refuse each time.
    pub fn parse(raw: &[u8], manifests: &Manifests) -> Result<Self, RegistryError> {
        let list: Vec<Registration> = serde_json::from_slice(raw).map_err(RegistryError::Shape)?;
        let mut by_sub = BTreeMap::new();
        let mut owners: BTreeMap<(String, String), String> = BTreeMap::new();
        for registration in list {
            let rule = |why| RegistryError::Rule {
                sub: registration.sub.clone(),
                why,
            };
            if registration.sub.is_empty() {
                return Err(rule("a sub is required"));
            }
            if Principal::from_subject(&registration.sub).is_some() {
                return Err(rule("the sub is a service of the closed list of callers"));
            }
            let declared = manifests
                .services()
                .iter()
                .any(|service| service.name == registration.service);
            let closed = Caller::ALL
                .iter()
                .any(|caller| caller.subject() == registration.service);
            if !declared || closed || registration.service == "iam" {
                return Err(rule("the service is none an outside service asks about"));
            }
            if !is_slug(&registration.org) || registration.org == "root" {
                return Err(rule("the org is a slug other than root"));
            }
            if registration.namespaces.is_empty() {
                return Err(rule("at least one namespace is required"));
            }
            let distinct: BTreeSet<_> = registration.namespaces.iter().collect();
            if distinct.len() != registration.namespaces.len()
                || registration
                    .namespaces
                    .iter()
                    .any(|namespace| namespace.is_empty() || namespace.contains('/'))
            {
                return Err(rule(
                    "a namespace is a non-empty name without a slash, once",
                ));
            }
            for namespace in &registration.namespaces {
                let key = (registration.service.clone(), namespace.clone());
                if let Some(owner) = owners.insert(key, registration.org.clone())
                    && owner != registration.org
                {
                    return Err(rule("a namespace belongs to another organization"));
                }
            }
            if by_sub.contains_key(&registration.sub) {
                return Err(rule("a sub is registered twice"));
            }
            by_sub.insert(registration.sub.clone(), Arc::new(registration));
        }
        Ok(Self {
            by_sub: Arc::new(by_sub),
        })
    }

    pub(crate) fn find(&self, sub: &str) -> Option<Arc<Registration>> {
        self.by_sub.get(sub).cloned()
    }
}

/// One slice, whatever principal and resource are asked for: the
/// slice a registration built for the question.
pub(crate) struct Fixed(EntitySlice);

impl Fixed {
    pub(crate) fn of(slice: EntitySlice) -> Self {
        Self(slice)
    }
}

impl decision::EntitySource for Fixed {
    async fn slice(
        &self,
        _principal: &cedar_policy::EntityUid,
        _resource: &cedar_policy::EntityUid,
    ) -> Result<EntitySlice, decision::Cause> {
        Ok(self.0.clone())
    }
}
