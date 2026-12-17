//! What a store held of an agent before migration 000005, decided
//! after it as of the bot it now is (ADR-0203), against Postgres:
//! `make -C policy stack-up suites`.

#![cfg(test)]

mod binding_client;
mod caller_tokens;
mod listening;

use binding_client::{Listening, listening, token_of};
use serde_json::{Value, json};
use sqlx::PgPool;
use sqlx::migrate::Migrator;

type Named = (&'static str, &'static str);

const LEE: Named = ("Iam::User", "grn:acme/iam/user/lee");
const BOT: Named = ("Iam::Bot", "grn:acme/iam/bot/bot");
const PEER: Named = ("Iam::Bot", "grn:acme/iam/bot/peer");
const SUPERVISOR: Named = ("Iam::Supervisor", "grn:acme/iam/supervisor/host");
const OPERATOR: Named = ("Iam::Operator", "grn:acme/iam/operator/hosted");
const GUARDRAIL: &str = "grn:acme/iam/policy/no-reading-bot";

static MIGRATIONS: Migrator = sqlx::migrate!("../../migrations");

/// The last migration before the rename.
const BEFORE: i64 = 4;

/// Acme as the platform wrote it before the rename: two agents, a
/// supervisor holding one, an operator delegated `agent.activate`, lee
/// a member, peer a member by a role link naming it as an agent, and a
/// guardrail forbidding `agent.read` on the other.
const SEED: &str = r#"
INSERT INTO entities (entity_type, entity_id, sequence, document) VALUES
 ('Iam::OrgMembers', 'grn:root/iam/org/acme', 1,
  '{"uid": {"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"}, "attrs": {}, "parents": []}'),
 ('Iam::Org', 'grn:root/iam/org/acme', 1,
  '{"uid": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"},
    "attrs": {"org": {"__entity": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}},
              "members": {"__entity": {"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"}}},
    "parents": []}'),
 ('Iam::User', 'grn:acme/iam/user/lee', 1,
  '{"uid": {"type": "Iam::User", "id": "grn:acme/iam/user/lee"}, "attrs": {},
    "parents": [{"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"}]}'),
 ('Iam::Agent', 'grn:acme/iam/agent/bot', 7,
  '{"uid": {"type": "Iam::Agent", "id": "grn:acme/iam/agent/bot"},
    "attrs": {"org": {"__entity": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}}},
    "parents": [{"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"},
                {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}]}'),
 ('Iam::Agent', 'grn:acme/iam/agent/peer', 1,
  '{"uid": {"type": "Iam::Agent", "id": "grn:acme/iam/agent/peer"},
    "attrs": {"org": {"__entity": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}}},
    "parents": [{"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"},
                {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}]}'),
 ('Iam::Supervisor', 'grn:acme/iam/supervisor/host', 1,
  '{"uid": {"type": "Iam::Supervisor", "id": "grn:acme/iam/supervisor/host"},
    "attrs": {"org": {"__entity": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}},
              "agent": {"__entity": {"type": "Iam::Agent", "id": "grn:acme/iam/agent/bot"}}},
    "parents": [{"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"},
                {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}]}'),
 ('Iam::Operator', 'grn:acme/iam/operator/hosted', 1,
  '{"uid": {"type": "Iam::Operator", "id": "grn:acme/iam/operator/hosted"},
    "attrs": {"org": {"__entity": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}},
              "operations": ["iam:agent.activate"]},
    "parents": [{"type": "Iam::OrgMembers", "id": "grn:root/iam/org/acme"},
                {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}]}');

INSERT INTO entity_references (entity_type, entity_id, target_type, target_id)
SELECT entity_type, entity_id, 'Iam::OrgMembers', 'grn:root/iam/org/acme'
FROM entities WHERE entity_type <> 'Iam::OrgMembers'
UNION ALL
SELECT entity_type, entity_id, 'Iam::Org', 'grn:root/iam/org/acme'
FROM entities WHERE entity_type IN ('Iam::Agent', 'Iam::Supervisor', 'Iam::Operator')
UNION ALL
SELECT 'Iam::Supervisor', 'grn:acme/iam/supervisor/host', 'Iam::Agent', 'grn:acme/iam/agent/bot';

INSERT INTO policies (grn, org_grn, name, status, default_version) VALUES
 ('grn:acme/iam/policy/lee-member', 'grn:root/iam/org/acme', 'lee', 'active', 1),
 ('grn:acme/iam/policy/peer-member', 'grn:root/iam/org/acme', 'peer', 'active', 1),
 ('grn:acme/iam/policy/no-reading-bot', 'grn:root/iam/org/acme', 'no reading bot', 'active', 1);

INSERT INTO policy_versions (policy_grn, version, body, created_by) VALUES
 ('grn:acme/iam/policy/lee-member', 1,
  '{"kind": "role_link", "role": "member", "scope": "organization",
    "principal": {"type": "Iam::User", "id": "grn:acme/iam/user/lee"},
    "resource": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}}', 'test'),
 ('grn:acme/iam/policy/peer-member', 1,
  '{"kind": "role_link", "role": "member", "scope": "organization",
    "principal": {"type": "Iam::Agent", "id": "grn:acme/iam/agent/peer"},
    "resource": {"type": "Iam::Org", "id": "grn:root/iam/org/acme"}}', 'test'),
 ('grn:acme/iam/policy/no-reading-bot', 1,
  '{"kind": "guardrail",
    "source": "forbid (principal, action == Iam :: Action :: \"agent.read\", resource == Iam::Agent::\"grn:acme/iam/agent/bot\");"}',
  'grn:acme/iam/agent/peer');

INSERT INTO audit_records (org_grn, kind, service, subject, action, resource, outcome, policy_ids, identity, bucket)
VALUES ('grn:root/iam/org/acme', 'denial', 'iam', 'grn:acme/iam/agent/peer', 'iam:agent.activate',
        'grn:acme/iam/agent/bot', 'deny', '{supervisor-agent-activate}', 'seeded', 1);
"#;

/// Every place a store keeps a name, as text.
const DUMP: &str = r#"
SELECT coalesce(string_agg(row, E'\n' ORDER BY row), '') FROM (
    SELECT concat_ws(' ', entity_type, entity_id, sequence, document) AS row FROM entities
    UNION ALL SELECT concat_ws(' ', entity_type, entity_id, target_type, target_id) FROM entity_references
    UNION ALL SELECT concat_ws(' ', policy_grn, version, body, created_by) FROM policy_versions
    UNION ALL SELECT concat_ws(' ', subject, action, resource, policy_ids) FROM audit_records
) rows
"#;

async fn seeded_before_the_rename(pool: &PgPool) {
    MIGRATIONS.run_to(BEFORE, pool).await.unwrap();
    sqlx::raw_sql(SEED).execute(pool).await.unwrap();
}

async fn dump(pool: &PgPool) -> String {
    sqlx::query_scalar(DUMP).fetch_one(pool).await.unwrap()
}

async fn decide(service: &Listening, who: Named, action: &str, what: Named) -> Value {
    let entity = |named: Named| json!({"type": named.0, "id": named.1});
    let question = json!({
        "subject": entity(who),
        "action": {"name": action},
        "resource": entity(what),
    });
    let reply = service
        .call(
            "POST",
            "/access/v1/evaluation",
            Some(&token_of("platform")),
            &[],
            Some(&question),
        )
        .await;
    assert_eq!(reply.status, 200, "{}", reply.body);
    reply.json()
}

#[sqlx::test(migrations = false)]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_forbid_written_on_an_agent_action_forbids_the_bot_action(pool: PgPool) {
    seeded_before_the_rename(&pool).await;
    MIGRATIONS.run(&pool).await.unwrap();
    let service = listening(pool).await;

    let forbidden = decide(&service, LEE, "iam:bot.read", BOT).await;
    assert_eq!(forbidden["decision"], json!(false), "{forbidden}");
    assert_eq!(
        forbidden["context"]["reasons"][0]["policy_id"],
        json!(GUARDRAIL),
        "{forbidden}"
    );

    // The control: the bot the guardrail does not name, read by the
    // same member.
    let allowed = decide(&service, LEE, "iam:bot.read", PEER).await;
    assert_eq!(allowed["decision"], json!(true), "{allowed}");
}

#[sqlx::test(migrations = false)]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_role_link_a_supervisor_and_an_operator_written_of_an_agent_hold_for_the_bot(
    pool: PgPool,
) {
    seeded_before_the_rename(&pool).await;
    MIGRATIONS.run(&pool).await.unwrap();
    let service = listening(pool).await;

    let linked = decide(&service, PEER, "iam:bot.read", PEER).await;
    assert_eq!(linked["decision"], json!(true), "{linked}");

    let held = decide(&service, SUPERVISOR, "iam:bot.activate", BOT).await;
    assert_eq!(held["decision"], json!(true), "{held}");
    // The control: the bot the supervisor does not hold.
    let other = decide(&service, SUPERVISOR, "iam:bot.activate", PEER).await;
    assert_eq!(other["decision"], json!(false), "{other}");

    let delegated = decide(&service, OPERATOR, "iam:bot.activate", BOT).await;
    assert_eq!(delegated["decision"], json!(true), "{delegated}");
    // The control: an operation the delegation does not hold.
    let undelegated = decide(&service, OPERATOR, "iam:bot.configure", BOT).await;
    assert_eq!(undelegated["decision"], json!(false), "{undelegated}");
}

#[sqlx::test(migrations = false)]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_rename_leaves_no_agent_name_a_second_run_changes_nothing_and_versions_stay_append_only(
    pool: PgPool,
) {
    seeded_before_the_rename(&pool).await;
    let before = dump(&pool).await;
    assert!(before.contains("iam/agent/"), "{before}");
    MIGRATIONS.run(&pool).await.unwrap();

    let after = dump(&pool).await;
    for agent in [
        "Iam::Agent",
        "Iam :: Agent",
        "iam/agent/",
        "iam:agent",
        "\"agent.",
        "\"agent\"",
        "-agent-",
    ] {
        assert!(!after.contains(agent), "{agent} left in:\n{after}");
    }
    // The renamed agent keeps the sequence it was written at.
    assert!(
        after.contains("Iam::Bot grn:acme/iam/bot/bot 7 "),
        "{after}"
    );

    let rename = MIGRATIONS
        .migrations
        .iter()
        .find(|migration| migration.version == BEFORE + 1)
        .unwrap();
    let mut again = pool.begin().await.unwrap();
    sqlx::raw_sql(rename.sql.clone())
        .execute(&mut *again)
        .await
        .unwrap();
    again.commit().await.unwrap();
    assert_eq!(dump(&pool).await, after);

    let rewritten = sqlx::query("UPDATE policy_versions SET created_by = 'test'")
        .execute(&pool)
        .await;
    assert!(
        rewritten
            .unwrap_err()
            .to_string()
            .contains("policy_versions is append-only")
    );
}

#[sqlx::test(migrations = false)]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_bot_holding_an_agents_identifier_refuses_the_rename_and_changes_nothing(pool: PgPool) {
    seeded_before_the_rename(&pool).await;
    sqlx::raw_sql(
        r#"INSERT INTO entities (entity_type, entity_id, sequence, document) VALUES
           ('Iam::Bot', 'grn:acme/iam/bot/peer', 1,
            '{"uid": {"type": "Iam::Bot", "id": "grn:acme/iam/bot/peer"}, "attrs": {}, "parents": []}')"#,
    )
    .execute(&pool)
    .await
    .unwrap();
    let before = dump(&pool).await;

    let refused = MIGRATIONS.run(&pool).await.unwrap_err().to_string();
    assert!(
        refused.contains("and a bot hold one identifier"),
        "{refused}"
    );
    assert_eq!(dump(&pool).await, before);

    // The control: with the bot gone, the same store migrates.
    sqlx::query("DELETE FROM entities WHERE entity_type = 'Iam::Bot'")
        .execute(&pool)
        .await
        .unwrap();
    MIGRATIONS.run(&pool).await.unwrap();
}
