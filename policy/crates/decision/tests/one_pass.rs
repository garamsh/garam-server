//! What the questions of one request share: each is decided against its
//! own organizations and its own principal's composition, whatever was
//! asked before it.

#![cfg(test)]

mod fixture;

use std::sync::Mutex;

use cedar_policy::{EntityUid, PolicyId};
use decision::{
    Cause, Decision, EntitySlice, EntitySource, OnePass, OrgGrn, OrgPolicies, Outcome,
    PolicySource, Reason, Role, RoleLink, RoleScope,
};
use fixture::{
    ACME, BOT, GLOBEX, IDLE_OPERATOR, KIM, LEE, MIA, Named, OPERATOR, OUTSIDER, RIVAL, World,
    evaluation, link, policy, workers,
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
    links: Vec<RoleLink>,
    read: Mutex<Vec<String>>,
}

impl Two {
    fn new() -> Self {
        Self {
            world: World::new(),
            links: Vec::new(),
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
        let links = if org.as_str() == ACME.1 {
            self.links.clone()
        } else {
            Vec::new()
        };
        Ok(OrgPolicies {
            permits,
            guardrails,
            links,
            earlier: Default::default(),
            both: Default::default(),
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

/// One decision as text, its reasons sorted: the authorizer lists them in
/// no order.
async fn said<P: PolicySource>(
    two: &Two,
    policies: &P,
    who: Named,
    action: &str,
    what: Named,
) -> String {
    let decided = two
        .world
        .engine
        .evaluate(policies, two, &evaluation(who, action, what))
        .await;
    match decided {
        Ok(decision) => {
            let mut reasons: Vec<String> = decision
                .reasons
                .iter()
                .map(|reason| format!("{reason:?}"))
                .collect();
            reasons.sort();
            format!("{:?} {reasons:?}", decision.outcome)
        }
        Err(error) => format!("refused: {error}"),
    }
}

/// Permits, guardrails and role links together: every question of a batch
/// is answered as it is alone, in whatever order the batch asks them.
#[tokio::test]
async fn a_shared_read_answers_as_a_read_for_each_question() {
    let mut two = Two::new();
    two.links = workers();
    two.links
        .push(link(Role::Member, RoleScope::Organization, LEE, ACME));
    let principals = [LEE, KIM, MIA, OUTSIDER, BOT, OPERATOR, IDLE_OPERATOR];
    let actions = ["iam:bot.watch", "iam:bot.configure", "iam:message.send"];
    let resources = [BOT, RIVAL];
    let mut asked = Vec::new();
    for who in principals {
        for action in actions {
            for what in resources {
                asked.push((who, action, what));
            }
        }
    }

    let mut alone = Vec::new();
    for &(who, action, what) in &asked {
        alone.push(said(&two, &two, who, action, what).await);
    }

    for reversed in [false, true] {
        let one = OnePass::new(&two);
        let mut order: Vec<usize> = (0..asked.len()).collect();
        if reversed {
            order.reverse();
        }
        for n in order {
            let (who, action, what) = asked[n];
            let shared = said(&two, &one, who, action, what).await;
            assert_eq!(shared, alone[n], "{who:?} {action} {what:?}");
        }
    }
    assert!(alone.iter().any(|answer| answer.starts_with("Allow")));
    assert!(alone.iter().any(|answer| answer.starts_with("Deny")));
}
