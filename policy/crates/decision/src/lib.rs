//! Decides a request against the system tier, an organization's
//! policies and the entities they read, with the `cedar-policy` crate.
//! Any evaluation error is a deny (ADR-0137).

mod decision;
mod divided;
mod engine;
mod entity_source;
mod error;
mod guardrail;
mod policy_source;
mod role_link;
mod system_tier;

pub use decision::{Decision, Outcome, Reason};
pub use engine::{Engine, EntityRef, Evaluation, Gathered, Policies, entity_uid};
pub use entity_source::{BatchSource, EntitySlice, EntitySource};
pub use error::{Cause, Error};
pub use guardrail::{Hold, hold, names_principal, on_everybody};
pub use policy_source::{OnePass, OrgGrn, OrgPolicies, PolicySource};
pub use role_link::{Role, RoleLink, RoleScope};
