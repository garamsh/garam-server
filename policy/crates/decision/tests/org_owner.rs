#![cfg(test)]

mod fixture;

use cedar_policy::{EntityUid, EvalResult, PolicyId};
use decision::{Cause, EntityRef, EntitySlice, EntitySource, OrgGrn, Outcome, Reason};
use fixture::{ACME, BOT, ENG, GLOBEX, Named, RIVAL, World};

/// The fixture's directory as the store answers it: the resource's
/// `org` is the organization of the slice.
struct Directory(World);

impl EntitySource for Directory {
    async fn slice(&self, _: &EntityUid, resource: &EntityUid) -> Result<EntitySlice, Cause> {
        let entities = self.0.entities.clone();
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

async fn ask(owner: Named, what: Named) -> decision::Decision {
    let world = World::new();
    let engine = world.engine.clone();
    engine
        .evaluate_org_owner(
            &Directory(world),
            &OrgGrn::new(owner.1),
            EntityRef {
                entity_type: what.0,
                id: what.1,
            },
        )
        .await
        .expect("the question is decided")
}

/// An organization as a bot's owner is permitted what lies inside it,
/// and no permit is needed for that (ADR-0362 decision 6).
#[tokio::test]
async fn an_organization_is_allowed_what_lies_inside_it() {
    for inside in [ACME, ENG, BOT] {
        let decision = ask(ACME, inside).await;
        assert_eq!(decision.outcome, Outcome::Allow, "{inside:?}");
        assert!(decision.reasons.is_empty(), "{:?}", decision.reasons);
    }
}

/// Another organization's resource lies outside it, and the deny names
/// tenant isolation.
#[tokio::test]
async fn an_organization_is_denied_what_lies_in_another() {
    for outside in [GLOBEX, RIVAL] {
        let decision = ask(ACME, outside).await;
        assert_eq!(decision.outcome, Outcome::Deny, "{outside:?}");
        assert_eq!(
            decision.reasons,
            [Reason::Policy(PolicyId::new("tenant-isolation"))]
        );
    }
    // The control: globex is allowed its own.
    assert_eq!(ask(GLOBEX, RIVAL).await.outcome, Outcome::Allow);
}

/// A resource the store does not hold lies inside no organization.
#[tokio::test]
async fn a_resource_the_store_does_not_hold_is_denied() {
    let decision = ask(ACME, ("Iam::Bot", "grn:acme/iam/bot/absent")).await;
    assert_eq!(decision.outcome, Outcome::Deny);
}
