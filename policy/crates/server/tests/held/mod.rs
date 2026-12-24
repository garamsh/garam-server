//! What a faked store holds for a batch, which answers for the entities
//! it was told of alone, as the store does.

use std::collections::HashSet;

use cedar_policy::EntityUid;
use decision::{Cause, EntitySlice, EntitySource};

pub struct Held<S> {
    source: S,
    named: HashSet<EntityUid>,
}

impl<S> Held<S> {
    pub fn of(source: S, named: &[EntityUid]) -> Self {
        Self {
            source,
            named: named.iter().cloned().collect(),
        }
    }
}

impl<S: EntitySource + Sync> EntitySource for Held<S> {
    async fn slice(
        &self,
        principal: &EntityUid,
        resource: &EntityUid,
    ) -> Result<EntitySlice, Cause> {
        for entity in [principal, resource] {
            if !self.named.contains(entity) {
                return Err(format!("{entity} was not named ahead of the batch").into());
            }
        }
        self.source.slice(principal, resource).await
    }
}
