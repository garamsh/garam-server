//! What the questions of one request share: each is decided against its
//! own organizations and its own principal's composition, whatever was
//! asked before it.

#![cfg(test)]

mod fixture;

use std::sync::Mutex;

use cedar_policy::{EntityUid, PolicyId};
use decision::{
    Cause, Decision, EntitySlice, EntitySource, OnePass, OrgGrn, OrgPolicies, Outcome,
    PolicySource, Reason,
};
use fixture::{
    ACME, BOT, GLOBEX, IDLE_OPERATOR, LEE, MIA, Named, RIVAL, World, evaluation, policy,
};

const ACME_WATCH: &str = r#"permit (
    principal,
    action == Iam::Action::"bot.watch",
    resource in Iam::Org::"grn:root/iam/org/acme"
);"#;
const ACME_CONFIGURE: &str = r#"permit (
    principal,
    action == Iam::Action::"bot.configure",
    resource in Iam::Org::"grn:root/iam/org/acme"
);"#;
const ACME_NO_SEND: &str = r#"forbid (
    principal,
    action == Iam::Action::"message.send",
    resource
);"#;
const GLOBEX_WATCH: &str = r#"permit (
    principal,
    action == Iam::Action::"bot.watch",
    resource in Iam::Org::"grn:root/iam/org/globex"
);"#;

/// Acme's and globex's stores, keeping which organizations were read.
struct Two {
    world: World,
    read: Mutex<Vec<String>>,
}

impl Two {
    fn new() -> Self {
        Self {
            world: World::new(),
            read: Mutex::default(),
        }
    }

    async fn ask<P: PolicySource>(
        &self,
        policies: &P,
        who: Named,
        action: &str,
        what: Named,
    ) -> Decision {
        self.world
            .engine
            .evaluate(policies, self, &evaluation(who, action, what))
            .await
            .unwrap()
    }
}

impl PolicySource for Two {
    async fn active(&self, org: &OrgGrn) -> Result<OrgPolicies, Cause> {
        self.read.lock().unwrap().push(org.as_str().to_owned());
        let permits = if org.as_str() == ACME.1 {
            vec![
                policy("acme-watch", ACME_WATCH),
                policy("acme-configure", ACME_CONFIGURE),
            ]
        } else {
            vec![policy("globex-watch", GLOBEX_WATCH)]
        };
        let guardrails = if org.as_str() == ACME.1 {
            vec![policy("no-send", ACME_NO_SEND)]
        } else {
            Vec::new()
        };
        Ok(OrgPolicies {
            permits,
            guardrails,
            ..OrgPolicies::default()
        })
    }
}

impl EntitySource for Two {
    async fn slice(&self, _: &EntityUid, resource: &EntityUid) -> Result<EntitySlice, Cause> {
        let org = if resource.id().unescaped().starts_with("grn:globex/") {
            GLOBEX.1
        } else {
            ACME.1
        };
        Ok(EntitySlice {
            entities: self.world.entities.clone(),
            org: Some(OrgGrn::new(org)),
        })
    }
}

#[tokio::test]
async fn each_question_is_decided_by_its_resources_organization() {
    let two = Two::new();
    let one = OnePass::new(&two);

    let acme = two.ask(&one, LEE, "iam:bot.watch", BOT).await;
    let globex = two.ask(&one, MIA, "iam:bot.watch", RIVAL).await;

    assert_eq!(acme.outcome, Outcome::Allow);
    assert_eq!(globex.outcome, Outcome::Allow);
    assert_eq!(*two.read.lock().unwrap(), [ACME.1, GLOBEX.1]);
}

#[tokio::test]
async fn a_send_from_another_organization_meets_the_senders_guardrails() {
    let two = Two::new();
    let one = OnePass::new(&two);
    let guardrail = Reason::Policy(PolicyId::new(format!("{}/no-send", ACME.1)));

    // Of the same resource organization and no sender's.
    two.ask(&one, MIA, "iam:bot.watch", RIVAL).await;
    let sent = two.ask(&one, BOT, "iam:message.send", RIVAL).await;

    assert_eq!(sent.outcome, Outcome::Deny);
    assert!(sent.reasons.contains(&guardrail), "{:?}", sent.reasons);
}

#[tokio::test]
async fn an_operator_and_a_user_are_each_composed_their_own() {
    for operator_first in [true, false] {
        let two = Two::new();
        let one = OnePass::new(&two);
        let mut asked = [IDLE_OPERATOR, LEE];
        if !operator_first {
            asked.reverse();
        }

        for who in asked {
            let decided = two.ask(&one, who, "iam:bot.configure", BOT).await;

            let expected = if who == LEE {
                Outcome::Allow
            } else {
                Outcome::Deny
            };
            assert_eq!(decided.outcome, expected, "{who:?}");
        }
    }
}
