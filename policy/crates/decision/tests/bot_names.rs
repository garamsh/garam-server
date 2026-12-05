//! The `agent` and `bot` names side by side (ADR-0203): every system
//! policy that names them reaches the same decision on either form.

#![cfg(test)]

mod fixture;

use decision::{Outcome, Reason};
use fixture::*;
use serde_json::{Value, json};

const B_BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/bot");
const B_PEER: Named = ("Iam::Bot", "grn:acme/iam/bot/peer");
const B_RIVAL: Named = ("Iam::Bot", "grn:globex/iam/bot/rival");
const B_SUPERVISOR: Named = ("Iam::Supervisor", "grn:acme/iam/supervisor/bot-host");

/// The delegated operations an `agent` and a `bot` name both spell,
/// with the system policy that permits each.
const DELEGATED: [(&str, &str); 8] = [
    (".create", "operator-agent-create"),
    (".configure", "operator-agent-configure"),
    (".activate", "operator-agent-activate"),
    (".recover", "operator-agent-recover"),
    (".execution-read", "operator-agent-execution-read"),
    (".replace", "operator-agent-replace"),
    ("-template.read", "operator-agent-template-read"),
    ("-template.publish", "operator-agent-template-publish"),
];

fn reference(named: Named) -> Value {
    json!({"type": named.0, "id": named.1})
}

fn stored(named: Named, attrs: Value, parents: &[Named]) -> Value {
    let parents: Vec<Value> = parents.iter().copied().map(reference).collect();
    json!({"uid": reference(named), "attrs": attrs, "parents": parents})
}

fn in_org(named: Named, org: Named, members: Named) -> Value {
    stored(
        named,
        json!({"org": {"__entity": reference(org)}}),
        &[members, org],
    )
}

/// The shared directory, the same organizations' bots, and `extra`.
fn world(mut base: World, mut directory: Value, extra: Vec<Value>) -> World {
    let entities = directory.as_array_mut().expect("a list");
    entities.extend([
        in_org(B_BOT, ACME, ACME_MEMBERS),
        in_org(B_PEER, ACME, ACME_MEMBERS),
        in_org(B_RIVAL, GLOBEX, GLOBEX_MEMBERS),
        stored(
            B_SUPERVISOR,
            json!({
                "org": {"__entity": reference(ACME)},
                "bot": {"__entity": reference(B_BOT)},
            }),
            &[ACME_MEMBERS, ACME],
        ),
    ]);
    entities.extend(extra);
    base.entities = base.engine.entities(directory).expect("conforms");
    base
}

#[test]
fn an_operator_holding_either_name_of_an_operation_may_do_both() {
    const HOLDER: Named = ("Iam::Operator", "grn:acme/iam/operator/one");
    for (suffix, policy_id) in DELEGATED {
        for held in ["iam:agent", "iam:bot"] {
            let operator = stored(
                HOLDER,
                json!({
                    "org": {"__entity": reference(ACME)},
                    "operations": [format!("{held}{suffix}")],
                }),
                &[ACME_MEMBERS, ACME],
            );
            let world = world(World::new(), directory(), vec![operator]);
            let policies = world.compose(&[], &[]);
            for asked in ["iam:agent", "iam:bot"] {
                let action = format!("{asked}{suffix}");
                let decision = world.ask(&policies, HOLDER, &action, ACME);
                assert_eq!(decision.outcome, Outcome::Allow, "{held} {action}");
                assert_eq!(
                    decision.reasons,
                    vec![Reason::Policy(cedar_policy::PolicyId::new(policy_id))],
                    "{held} {action}"
                );
            }
        }
    }
}

#[test]
fn a_supervisor_activates_the_bot_it_holds_as_it_does_an_agent() {
    let world = world(World::new(), directory(), vec![]);
    let policies = world.compose(&[], &[]);
    for (action, who, held, other) in [
        ("iam:agent.activate", SUPERVISOR, BOT, PEER),
        ("iam:bot.activate", B_SUPERVISOR, B_BOT, B_PEER),
    ] {
        let allowed = world.ask(&policies, who, action, held);
        assert_eq!(allowed.outcome, Outcome::Allow, "{allowed:?}");
        let denied = world.ask(&policies, who, action, other);
        assert_eq!(denied.outcome, Outcome::Deny, "{denied:?}");
    }
}

#[test]
fn a_bot_sends_as_an_agent_does_and_the_two_forms_do_not_mix() {
    let apart = world(World::new(), directory(), vec![]);
    let policies = apart.compose(&[], &[]);
    for (from, near, far) in [(BOT, PEER, RIVAL), (B_BOT, B_PEER, B_RIVAL)] {
        let inside = apart.ask(&policies, from, "iam:message.send", near);
        let outside = apart.ask(&policies, from, "iam:message.send", far);
        assert_eq!(inside.outcome, Outcome::Allow, "{inside:?}");
        assert_eq!(outside.outcome, Outcome::Deny, "{outside:?}");
    }
    for (from, to) in [(BOT, B_PEER), (B_BOT, PEER)] {
        let mixed = apart.ask(&policies, from, "iam:message.send", to);
        assert_eq!(mixed.outcome, Outcome::Deny, "{mixed:?}");
    }
}

#[test]
fn consent_lifts_isolation_for_two_bots_as_for_two_agents() {
    let consenting = World::consenting(&[GLOBEX], &[ACME]);
    let mut both = directory();
    for entity in both.as_array_mut().expect("a list") {
        for (org, other) in [(ACME, GLOBEX), (GLOBEX, ACME)] {
            if entity["uid"] == reference(org) {
                entity["attrs"]["consents"] = json!([{"__entity": reference(other)}]);
            }
        }
    }
    let world = world(consenting, both, vec![]);
    let policies = world.compose(&[], &[]);
    for (from, to) in [(BOT, RIVAL), (B_BOT, B_RIVAL)] {
        let sent = world.ask(&policies, from, "iam:message.send", to);
        assert_eq!(sent.outcome, Outcome::Allow, "{sent:?}");
    }
    let mixed = world.ask(&policies, BOT, "iam:message.send", B_RIVAL);
    assert_eq!(mixed.outcome, Outcome::Deny, "{mixed:?}");
}
