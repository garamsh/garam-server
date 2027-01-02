//! The record against Postgres: `make -C policy stack-up suites`.

#![cfg(test)]

use std::time::{Duration, Instant};

use audit::{
    Denial, FAULT, Kind, MAX_FIELD_BYTES, MAX_LIVE_DENIALS, MAX_LIVE_TRIALS, Noted, Origin,
    Outcome, Recorded, Recorder, Trial, Tried, Write, Written, record_write,
};
use sqlx::PgPool;
use sqlx::migrate::Migrator;

static MIGRATIONS: Migrator = sqlx::migrate!("../../migrations");

const ACME: &str = "grn:root/iam/org/acme";
const GLOBEX: &str = "grn:root/iam/org/globex";
const LEE: &str = "grn:acme/iam/user/lee";
const BOT: &str = "grn:acme/iam/bot/bot";

/// A bound for a record that is expected to be written: long enough
/// that a loaded machine does not reach it.
const UNHURRIED: Duration = Duration::from_secs(30);

async fn hold(pool: &PgPool, org: &str) {
    sqlx::query(
        "INSERT INTO entities (entity_type, entity_id, sequence, document)
         VALUES ('Iam::Org', $1, 1, '{}'::jsonb)",
    )
    .bind(org)
    .execute(pool)
    .await
    .unwrap();
}

async fn write(pool: &PgPool) -> Written {
    let mut transaction = pool.begin().await.unwrap();
    let written = record_write(
        &mut transaction,
        &Origin {
            service: "platform".into(),
            subject: None,
            actor: None,
            askers: Vec::new(),
            part_of_change: None,
            undoes: None,
        },
        &Write {
            org: ACME,
            action: "iam:policy.create",
            policy: "grn:acme/iam/policy/p",
            outcome: Outcome::Created,
            from: None,
            to: Some(1),
            renamed: None,
            active: None,
        },
    )
    .await
    .unwrap();
    transaction.commit().await.unwrap();
    written
}

fn denial<'a>(subject: &'a str, policies: &'a [String]) -> Denial<'a> {
    Denial {
        service: "platform",
        subject,
        action: "iam:bot.watch",
        resource: BOT,
        actor: None,
        askers: &[],
        policies,
    }
}

fn ids(list: &[&str]) -> Vec<String> {
    list.iter().map(|id| (*id).to_owned()).collect()
}

async fn records(recorder: &Recorder, org: &str) -> Vec<audit::Record> {
    recorder.list(org, None, 100, None).await.unwrap().records
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_leaves_a_record_naming_the_policies_of_its_reasons_by_id(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool);
    let policies = ids(&["grn:acme/iam/policy/no-watch", FAULT]);

    assert_eq!(
        recorder.deny(&denial(LEE, &policies)).await,
        Recorded::Stored
    );

    let [record] = records(&recorder, ACME).await.try_into().unwrap();
    assert_eq!(record.kind, Kind::Denial);
    assert_eq!(record.subject.as_deref(), Some(LEE));
    assert_eq!(record.action.as_deref(), Some("iam:bot.watch"));
    assert_eq!(record.resource.as_deref(), Some(BOT));
    assert_eq!(
        record.policy_ids,
        ids(&[FAULT, "grn:acme/iam/policy/no-watch"])
    );
    assert_eq!(record.count, 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_asked_for_a_bot_names_the_bot_as_its_actor(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool);
    let none = ids(&[]);
    let actor = "grn:acme/iam/bot/helper";

    assert_eq!(
        recorder
            .deny(&Denial {
                actor: Some(actor),
                askers: &[],
                ..denial(LEE, &none)
            })
            .await,
        Recorded::Stored
    );
    // The control: the same denial with no actor is a record of its
    // own, which names none.
    assert_eq!(recorder.deny(&denial(LEE, &none)).await, Recorded::Stored);

    let all = records(&recorder, ACME).await;
    let mut actors: Vec<Option<&str>> = all.iter().map(|r| r.actor.as_deref()).collect();
    actors.sort_unstable();
    assert_eq!(actors, [None, Some(actor)]);
    assert!(all.iter().all(|r| r.subject.as_deref() == Some(LEE)));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_for_one_bot_does_not_collapse_into_another_bots(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool);
    let none = ids(&[]);
    let for_bot = |actor| Denial {
        actor: Some(actor),
        askers: &[],
        ..denial(LEE, &none)
    };

    assert_eq!(
        recorder.deny(&for_bot("grn:acme/iam/bot/a")).await,
        Recorded::Stored
    );
    assert_eq!(
        recorder.deny(&for_bot("grn:acme/iam/bot/b")).await,
        Recorded::Stored
    );
    // The control: the same bot again collapses.
    assert_eq!(
        recorder.deny(&for_bot("grn:acme/iam/bot/a")).await,
        Recorded::Collapsed
    );
    assert_eq!(records(&recorder, ACME).await.len(), 2);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn identical_denials_of_an_hour_collapse_whatever_the_order_of_their_reasons(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool);
    let forward = ids(&["grn:acme/iam/policy/a", "grn:acme/iam/policy/b"]);
    let backward = ids(&["grn:acme/iam/policy/b", "grn:acme/iam/policy/a"]);

    assert_eq!(
        recorder.deny(&denial(LEE, &forward)).await,
        Recorded::Stored
    );
    assert_eq!(
        recorder.deny(&denial(LEE, &backward)).await,
        Recorded::Collapsed
    );
    // The control: a different subject is a different denial.
    assert_eq!(
        recorder
            .deny(&denial("grn:acme/iam/user/kim", &forward))
            .await,
        Recorded::Stored
    );

    let all = records(&recorder, ACME).await;
    assert_eq!(all.len(), 2);
    let lee = all
        .iter()
        .find(|r| r.subject.as_deref() == Some(LEE))
        .unwrap();
    assert_eq!(lee.count, 2);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_of_an_organization_the_store_does_not_hold_is_omitted_and_counted(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool);
    let none = ids(&[]);
    let foreign = Denial {
        resource: "grn:globex/iam/bot/bot",
        ..denial(LEE, &none)
    };

    assert_eq!(recorder.deny(&foreign).await, Recorded::Omitted);
    assert_eq!(recorder.omitted(), 1);
    assert!(records(&recorder, GLOBEX).await.is_empty());
    // The control: the held organization's denial is recorded.
    assert_eq!(recorder.deny(&denial(LEE, &none)).await, Recorded::Stored);
    assert_eq!(recorder.omitted(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn past_the_cap_a_new_denial_is_counted_in_the_overflow_and_a_matching_one_collapses(
    pool: PgPool,
) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    assert_eq!(recorder.deny(&denial(LEE, &none)).await, Recorded::Stored);
    sqlx::query(
        "INSERT INTO audit_records
             (org_grn, kind, service, subject, action, resource, outcome,
              policy_ids, identity, bucket)
         SELECT $1, 'denial', 'platform', 'grn:acme/iam/user/u' || n,
                'iam:bot.watch', $2, 'deny', '{}', 'seed' || n, 0
         FROM generate_series(1, $3) AS n",
    )
    .bind(ACME)
    .bind(BOT)
    .bind(MAX_LIVE_DENIALS - 1)
    .execute(&pool)
    .await
    .unwrap();

    assert_eq!(
        recorder.deny(&denial(LEE, &none)).await,
        Recorded::Collapsed
    );
    assert_eq!(
        recorder.deny(&denial("grn:acme/iam/user/kim", &none)).await,
        Recorded::Overflowed
    );
    assert_eq!(
        recorder.deny(&denial("grn:acme/iam/user/ada", &none)).await,
        Recorded::Overflowed
    );

    let page = recorder.list(ACME, None, 1, None).await.unwrap();
    let [overflow] = page.records.try_into().unwrap();
    assert_eq!(overflow.kind, Kind::DenialOverflow);
    assert_eq!(overflow.count, 2);
    assert!(overflow.subject.is_none());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_past_the_retention_is_unread_and_swept_and_a_write_of_the_same_age_stays(
    pool: PgPool,
) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    recorder.deny(&denial(LEE, &none)).await;
    let mut transaction = pool.begin().await.unwrap();
    record_write(
        &mut transaction,
        &Origin {
            service: "platform".into(),
            subject: None,
            actor: None,
            askers: Vec::new(),
            part_of_change: None,
            undoes: None,
        },
        &Write {
            org: ACME,
            action: "iam:policy.create",
            policy: "grn:acme/iam/policy/p",
            outcome: Outcome::Created,
            from: None,
            to: Some(1),
            renamed: None,
            active: None,
        },
    )
    .await
    .unwrap();
    transaction.commit().await.unwrap();
    assert_eq!(records(&recorder, ACME).await.len(), 2);

    sqlx::query("UPDATE audit_records SET first_at = now() - interval '91 days', last_at = now() - interval '91 days'")
        .execute(&pool)
        .await
        .unwrap();
    let young = "grn:acme/iam/user/kim";
    recorder.deny(&denial(young, &none)).await;

    let read = records(&recorder, ACME).await;
    assert_eq!(
        read.len(),
        2,
        "the read excludes the old one before any sweep"
    );
    assert!(read.iter().any(|r| r.kind == Kind::Write));
    assert!(read.iter().any(|r| r.subject.as_deref() == Some(young)));
    assert_eq!(recorder.sweep().await.unwrap(), 1);
    let kept: i64 = sqlx::query_scalar("SELECT count(*) FROM audit_records")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert_eq!(kept, 2, "the write and the young denial stay");
    let read = records(&recorder, ACME).await;
    assert!(read.iter().any(|r| r.kind == Kind::Write));
    assert!(read.iter().any(|r| r.subject.as_deref() == Some(young)));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn deleting_an_organization_removes_its_records_and_no_other(pool: PgPool) {
    hold(&pool, ACME).await;
    hold(&pool, GLOBEX).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    recorder.deny(&denial(LEE, &none)).await;
    recorder
        .deny(&Denial {
            resource: "grn:globex/iam/bot/bot",
            ..denial("grn:globex/iam/user/gil", &none)
        })
        .await;

    sqlx::query(
        "UPDATE entities SET document = NULL
         WHERE entity_type = 'Iam::Org' AND entity_id = $1",
    )
    .bind(ACME)
    .execute(&pool)
    .await
    .unwrap();

    assert!(records(&recorder, ACME).await.is_empty());
    assert_eq!(records(&recorder, GLOBEX).await.len(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_that_cannot_be_recorded_is_logged_counted_and_goes_no_further(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    assert_eq!(recorder.deny(&denial(LEE, &none)).await, Recorded::Stored);
    assert_eq!(recorder.lost(), 0);

    sqlx::query("ALTER TABLE audit_records ADD CONSTRAINT refuse CHECK (false) NOT VALID")
        .execute(&pool)
        .await
        .unwrap();

    assert_eq!(
        recorder.deny(&denial("grn:acme/iam/user/kim", &none)).await,
        Recorded::Lost
    );
    assert_eq!(recorder.lost(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_record_that_blocks_is_given_up_at_its_bound_and_counted_as_lost(pool: PgPool) {
    hold(&pool, ACME).await;
    let bound = Duration::from_millis(300);
    let recorder = Recorder::new(pool.clone()).bounded(bound);
    let none = ids(&[]);
    let mut blocker = pool.begin().await.unwrap();
    sqlx::query("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))")
        .bind(ACME)
        .execute(&mut *blocker)
        .await
        .unwrap();

    let started = Instant::now();
    let recorded = recorder.deny(&denial(LEE, &none)).await;

    assert_eq!(recorded, Recorded::Lost);
    assert!(
        started.elapsed() < bound * 5,
        "answered after {:?}",
        started.elapsed()
    );
    assert_eq!(recorder.lost(), 1);
    blocker.rollback().await.unwrap();
    // The blocked record's connection may have been closed, so this
    // denial can open one: it is given a bound a loaded machine does
    // not reach, not the short one.
    assert_eq!(
        Recorder::new(pool.clone())
            .bounded(UNHURRIED)
            .deny(&denial(LEE, &none))
            .await,
        Recorded::Stored,
        "the connection the blocked record held is not left behind"
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_repeated_denial_is_counted_while_the_organization_s_lock_is_held(pool: PgPool) {
    hold(&pool, ACME).await;
    let none = ids(&[]);
    // A denial that waited for the lock would be given up at the bound
    // and answered as lost, so the bound only has to be one a loaded
    // machine does not reach: a denial that does not wait answers at
    // once.
    let recorder = Recorder::new(pool.clone()).bounded(UNHURRIED);
    let mut blocker = pool.begin().await.unwrap();
    assert_eq!(recorder.deny(&denial(LEE, &none)).await, Recorded::Stored);
    sqlx::query("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))")
        .bind(ACME)
        .execute(&mut *blocker)
        .await
        .unwrap();

    assert_eq!(
        recorder.deny(&denial(LEE, &none)).await,
        Recorded::Collapsed
    );
    blocker.rollback().await.unwrap();
    let records = records(&recorder, ACME).await;
    let lee = records
        .iter()
        .find(|record| record.subject.as_deref() == Some(LEE))
        .unwrap();
    assert_eq!(lee.count, 2);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_with_a_field_past_the_bound_is_answered_and_left_unrecorded(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    let exact = format!("grn:acme/iam/user/{}", "a".repeat(MAX_FIELD_BYTES - 18));
    assert_eq!(exact.len(), MAX_FIELD_BYTES);
    let long = format!("{exact}a");

    assert_eq!(
        recorder.deny(&denial(&exact, &none)).await,
        Recorded::Stored
    );
    for denial in [
        denial(&long, &none),
        Denial {
            action: &long,
            ..denial(LEE, &none)
        },
        Denial {
            resource: &format!("grn:acme/iam/bot/{long}"),
            ..denial(LEE, &none)
        },
        Denial {
            actor: Some(&format!("grn:acme/iam/bot/{long}")),
            askers: &[],
            ..denial(LEE, &none)
        },
    ] {
        assert_eq!(recorder.deny(&denial).await, Recorded::Omitted);
    }

    assert_eq!(recorder.omitted(), 4);
    assert_eq!(records(&recorder, ACME).await.len(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_store_itself_refuses_a_denial_field_past_the_bound(pool: PgPool) {
    hold(&pool, ACME).await;
    let long = "a".repeat(MAX_FIELD_BYTES + 1);

    let inserted = sqlx::query(
        "INSERT INTO audit_records
             (org_grn, kind, service, subject, action, resource, outcome,
              identity, bucket)
         VALUES ($1, 'denial', 'platform', $2, 'iam:bot.read', $3, 'deny', 'x', 0)",
    )
    .bind(ACME)
    .bind(&long)
    .bind(BOT)
    .execute(&pool)
    .await;

    assert!(inserted.is_err());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_store_holds_an_actor_on_a_denial_or_a_write_and_within_the_bound(pool: PgPool) {
    hold(&pool, ACME).await;
    let insert = |kind: &'static str, actor: String| {
        let pool = pool.clone();
        async move {
            let (outcome, identity, bucket) = match kind {
                "denial" => ("deny", Some("x"), Some(0_i64)),
                _ => ("created", None, None),
            };
            sqlx::query(
                "INSERT INTO audit_records
                     (org_grn, kind, service, subject, action, resource,
                      outcome, identity, bucket, actor)
                 VALUES ($1, $2, 'platform', $3, 'iam:bot.read', $4, $5, $6, $7, $8)",
            )
            .bind(ACME)
            .bind(kind)
            .bind(LEE)
            .bind(BOT)
            .bind(outcome)
            .bind(identity)
            .bind(bucket)
            .bind(actor)
            .execute(&pool)
            .await
        }
    };
    let within = "a".repeat(MAX_FIELD_BYTES);

    insert("write", "grn:acme/iam/bot/bot".to_owned())
        .await
        .unwrap();
    assert!(insert("denial", format!("{within}a")).await.is_err());
    // The control: a denial's actor within the bound is held.
    assert!(insert("denial", within).await.is_ok());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_is_recorded_while_its_organization_is_held_and_not_after_its_tombstone(
    pool: PgPool,
) {
    let recorder = Recorder::new(pool.clone());
    assert_eq!(write(&pool).await, Written::Omitted, "no entity at all");
    hold(&pool, ACME).await;
    assert_eq!(write(&pool).await, Written::Recorded);
    assert_eq!(records(&recorder, ACME).await.len(), 1);

    sqlx::query("UPDATE entities SET document = NULL WHERE entity_type = 'Iam::Org'")
        .execute(&pool)
        .await
        .unwrap();

    assert!(records(&recorder, ACME).await.is_empty());
    assert_eq!(write(&pool).await, Written::Omitted);
    assert!(records(&recorder, ACME).await.is_empty());
}

/// Holds the lock a new denial of `ACME` takes, until the returned
/// transaction ends.
async fn block(pool: &PgPool) -> sqlx::Transaction<'static, sqlx::Postgres> {
    let mut blocker = pool.begin().await.unwrap();
    sqlx::query("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))")
        .bind(ACME)
        .execute(&mut *blocker)
        .await
        .unwrap();
    blocker
}

fn strangers(n: usize) -> Vec<String> {
    (0..n)
        .map(|i| format!("grn:globex/iam/user/stranger-{i}"))
        .collect()
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_noted_to_a_full_queue_is_answered_and_counted_as_lost(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone())
        .queueing(2)
        .bounded(Duration::from_secs(300));
    let blocker = block(&pool).await;
    let none = ids(&[]);
    let who = strangers(10);

    // No await between the notes: the worker holds at most one, so at
    // least seven find the queue full, whatever it has taken.
    let noted: Vec<Noted> = who
        .iter()
        .map(|subject| recorder.note(&denial(subject, &none)))
        .collect();

    let lost = noted.iter().filter(|n| **n == Noted::Lost).count();
    assert!(lost >= 7, "{noted:?}");
    assert!(
        lost < noted.len(),
        "control: the queue took some: {noted:?}"
    );
    let counts = recorder.counts();
    assert_eq!(counts.lost, lost as u64);
    assert_eq!(counts.queue_full, lost as u64);
    blocker.rollback().await.unwrap();
    assert!(recorder.settled(Duration::from_secs(10)).await);
    assert_eq!(
        records(&recorder, ACME).await.len(),
        noted.len() - lost,
        "what the queue took is recorded"
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_denials_still_queued_at_shutdown_are_abandoned_and_counted_as_lost(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone()).bounded(Duration::from_secs(30));
    let blocker = block(&pool).await;
    let none = ids(&[]);
    for subject in strangers(3) {
        assert_eq!(recorder.note(&denial(&subject, &none)), Noted::Queued);
    }
    assert_eq!(recorder.counts().queued, 3);

    let started = Instant::now();
    let abandoned = recorder.finish(Duration::from_millis(300)).await;

    assert_eq!(abandoned, 3);
    assert!(started.elapsed() < Duration::from_secs(5));
    let counts = recorder.counts();
    assert_eq!((counts.lost, counts.queued), (3, 0));
    assert_eq!(
        recorder.note(&denial(LEE, &none)),
        Noted::Lost,
        "a stopped queue takes nothing"
    );
    blocker.rollback().await.unwrap();
    assert!(records(&recorder, ACME).await.is_empty());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_queue_the_store_keeps_up_with_is_emptied_at_shutdown_and_loses_nothing(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    let none = ids(&[]);
    for subject in strangers(3) {
        assert_eq!(recorder.note(&denial(&subject, &none)), Noted::Queued);
    }

    assert_eq!(recorder.finish(Duration::from_secs(10)).await, 0);

    assert_eq!(recorder.lost(), 0);
    assert_eq!(records(&recorder, ACME).await.len(), 3);
}

fn trial<'a>(subject: &'a str) -> Trial<'a> {
    Trial {
        org: ACME,
        service: "platform",
        asker: "grn:acme/iam/user/owen",
        subject,
        actor: None,
        action: "iam:bot.watch",
        resource: BOT,
        replaced: None,
        now: Tried::Deny,
        applied: Tried::Allow,
    }
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_trial_is_not_recorded_for_an_unheld_organization_or_with_a_long_field(pool: PgPool) {
    let recorder = Recorder::new(pool.clone());

    assert!(recorder.trial(&trial(LEE)).await.is_err());
    hold(&pool, ACME).await;
    assert!(recorder.trial(&trial(&"x".repeat(513))).await.is_err());
    recorder.trial(&trial(LEE)).await.unwrap();
    assert_eq!(records(&recorder, ACME).await.len(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn past_the_cap_a_new_trial_takes_the_place_of_the_oldest(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    recorder.trial(&trial(LEE)).await.unwrap();
    sqlx::query(
        "INSERT INTO audit_trials
             (org_grn, service, asker, subject, action, resource,
              decided_now, decided_applied, identity, bucket)
         SELECT $1, 'platform', 'a', 'b', 'c', 'd', 'deny', 'deny', n::text, 0
         FROM generate_series(2, $2) AS n",
    )
    .bind(ACME)
    .bind(MAX_LIVE_TRIALS)
    .execute(&pool)
    .await
    .unwrap();

    // The filled rows are one transaction's, so the one written before
    // them is the oldest.
    recorder.trial(&trial(BOT)).await.unwrap();
    let held: (i64, i64) =
        sqlx::query_as("SELECT count(*), count(*) FILTER (WHERE subject = $1) FROM audit_trials")
            .bind(LEE)
            .fetch_one(&pool)
            .await
            .unwrap();
    assert_eq!(held, (MAX_LIVE_TRIALS, 0));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_trial_past_the_retention_is_unread_and_swept(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    recorder.trial(&trial(LEE)).await.unwrap();
    sqlx::query("UPDATE audit_trials SET last_at = now() - interval '91 days'")
        .execute(&pool)
        .await
        .unwrap();

    assert!(records(&recorder, ACME).await.is_empty());
    assert_eq!(recorder.sweep().await.unwrap(), 1);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn deleting_an_organization_removes_its_trials(pool: PgPool) {
    hold(&pool, ACME).await;
    let recorder = Recorder::new(pool.clone());
    recorder.trial(&trial(LEE)).await.unwrap();

    sqlx::query("UPDATE entities SET document = NULL WHERE entity_id = $1")
        .bind(ACME)
        .execute(&pool)
        .await
        .unwrap();

    let held: i64 = sqlx::query_scalar("SELECT count(*) FROM audit_trials")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert_eq!(held, 0);
}

/// A write names the bot that made it for its subject, and the access
/// log reads it as that bot's.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_writes_record_names_the_bot_that_made_it(pool: PgPool) {
    hold(&pool, ACME).await;
    let mut transaction = pool.begin().await.unwrap();
    record_write(
        &mut transaction,
        &Origin {
            service: "platform".into(),
            subject: Some(LEE.into()),
            actor: Some(BOT.into()),
            askers: Vec::new(),
            part_of_change: None,
            undoes: None,
        },
        &Write {
            org: ACME,
            action: "iam:policy.create",
            policy: "grn:acme/iam/policy/p",
            outcome: Outcome::Created,
            from: None,
            to: Some(1),
            renamed: None,
            active: None,
        },
    )
    .await
    .unwrap();
    transaction.commit().await.unwrap();

    let all = records(&Recorder::new(pool), ACME).await;
    assert_eq!(all[0].actor.as_deref(), Some(BOT));
}
