use std::future::Future;

use cedar_policy::{Entities, EntityUid};

use crate::error::Cause;
use crate::policy_source::OrgGrn;

/// What one decision reads of the entity store.
#[derive(Debug, Clone)]
pub struct EntitySlice {
    /// The principal, the resource and everything each reaches, the
    /// resource's `Org` and `OrgMembers` among them (ADR-0137).
    pub entities: Entities,
    /// The organization `resource.org` names, absent when the store
    /// holds no such resource.
    pub org: Option<OrgGrn>,
}

/// Reads the entities a decision needs from the service's own store.
pub trait EntitySource {
    /// The slice for one principal and one resource.
    fn slice(
        &self,
        principal: &EntityUid,
        resource: &EntityUid,
    ) -> impl Future<Output = Result<EntitySlice, Cause>> + Send;
}

/// Reads at once what the questions of one batch need.
pub trait BatchSource: EntitySource {
    /// What was read, whose slices are those the source would answer.
    type Held: EntitySource + Send + Sync;

    /// Reads every entity of `named` and everything each reaches. A
    /// slice is asked of what is held for those of `named` alone.
    fn hold(&self, named: &[EntityUid]) -> impl Future<Output = Result<Self::Held, Cause>> + Send;
}
