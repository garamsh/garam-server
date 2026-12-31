//! What the access log reads of the record, against Postgres:
//! `make -C policy stack-up suites`.

#![cfg(test)]

use audit::{Access, Accessed, Position, Recorder, Search, WhoKind};
use sqlx::PgPool;
use sqlx::migrate::Migrator;

static MIGRATIONS: Migrator = sqlx::migrate!("../../migrations");

const ACME: &str = "grn:root/iam/org/acme";
const GLOBEX: &str = "grn:root/iam/org/globex";
const LEE: &str = "grn:root/iam/user/lee";
const KIM: &str = "grn:root/iam/user/kim";
const BOT: &str = "grn:acme/iam/bot/bot";
const ORG_BOT: &str = "grn:acme/iam/bot/shared";
const CONNECTOR: &str = "grn:acme/iam/operator/cluster";
const LINK: &str = "grn:acme/iam/policy/link-member-0011";

/// Noon of a day a few days back, in microseconds, which no
/// retention reaches.
async fn noon(pool: &PgPool) -> i64 {
    sqlx::query_scalar(
        "SELECT (extract(epoch FROM
             date_trunc('day', now() - interval '3 days', 'UTC') + interval '12 hours'
         ) * 1000000)::bigint",
    )
    .fetch_one(pool)
    .await
    .unwrap()
}

/// One row, written as the service writes one, at a chosen time.
struct Row<'a> {
    org: &'a str,
    kind: &'a str,
    at: i64,
    subject: Option<&'a str>,
    actor: Option<&'a str>,
    askers: &'a [&'a str],
    action: &'a str,
    resource: &'a str,
    renamed: Option<(&'a str, &'a str)>,
    part_of_change: Option<i64>,
}

impl<'a> Row<'a> {
    fn write(at: i64, subject: Option<&'a str>, resource: &'a str) -> Self {
        Self {
            org: ACME,
            kind: "write",
            at,
            subject,
            actor: None,
            askers: &[],
            action: "iam:policy.create",
            resource,
            renamed: None,
            part_of_change: None,
        }
    }

    fn denial(at: i64, subject: &'a str, resource: &'a str) -> Self {
        Self {
            kind: "denial",
            action: "iam:bot.watch",
            ..Self::write(at, Some(subject), resource)
        }
    }

    async fn insert(&self, pool: &PgPool) -> i64 {
        let denial = self.kind == "denial";
        sqlx::query_scalar(
            "INSERT INTO audit_records
                 (org_grn, kind, first_at, last_at, service, subject, actor, askers,
                  action, resource, outcome, policy_ids, identity, bucket,
                  name_from, name_to, part_of_change)
             VALUES ($1, $2, timestamptz 'epoch' + $3 * interval '1 microsecond',
                     timestamptz 'epoch' + $3 * interval '1 microsecond', 'platform',
                     $4, $5, $6, $7, $8, $9, '{}', $10, $11, $12, $13, $14)
             RETURNING id",
        )
        .bind(self.org)
        .bind(self.kind)
        .bind(self.at)
        .bind(self.subject)
        .bind(self.actor)
        .bind(
            self.askers
                .iter()
                .map(|&a| a.to_owned())
                .collect::<Vec<_>>(),
        )
        .bind(self.action)
        .bind(self.resource)
        .bind(match (denial, self.renamed) {
            (true, _) => "deny",
            (false, Some(_)) => "renamed",
            (false, None) => "created",
        })
        .bind(denial.then(|| format!("{}{}{}", self.resource, self.at, self.action)))
        .bind(denial.then_some(self.at / 3_600_000_000))
        .bind(self.renamed.map(|(from, _)| from))
        .bind(self.renamed.map(|(_, to)| to))
        .bind(self.part_of_change)
        .fetch_one(pool)
        .await
        .unwrap()
    }
}

fn asking<'a>() -> Access<'a> {
    Access {
        org: ACME,
        who: &[],
        who_kind: WhoKind::Any,
        search: None,
        writes: true,
        denials: true,
        actions: &[],
        from: None,
        to: None,
        automatic: false,
        count_automatic: false,
        before: None,
        limit: 100,
        reserved: &["link-", "doc-"],
    }
}

async fn ids(pool: &PgPool, asked: Access<'_>) -> Vec<i64> {
    read(pool, asked)
        .await
        .records
        .iter()
        .map(|record| record.id)
        .collect()
}

async fn read(pool: &PgPool, asked: Access<'_>) -> Accessed {
    Recorder::new(pool.clone()).access(&asked).await.unwrap()
}

/// Records at one time are walked one at a time, each once, whatever
/// kind they are, and in the order of the time before the order of the
/// IDs.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn records_of_one_time_are_each_read_once_across_pages(pool: PgPool) {
    let at = noon(&pool).await;
    let later = Row::write(at + 1, Some(LEE), "grn:acme/iam/policy/d")
        .insert(&pool)
        .await;
    let first = Row::write(at, Some(LEE), "grn:acme/iam/policy/a")
        .insert(&pool)
        .await;
    let second = Row::denial(at, LEE, BOT).insert(&pool).await;
    let third = Row::write(at, Some(LEE), "grn:acme/iam/policy/c")
        .insert(&pool)
        .await;

    let mut walked = Vec::new();
    let mut before = None;
    loop {
        let page = read(
            &pool,
            Access {
                before,
                limit: 1,
                ..asking()
            },
        )
        .await;
        let Some(record) = page.records.first() else {
            break;
        };
        walked.push(record.id);
        before = Some(Position {
            at: record.first_at,
            id: record.id,
        });
        assert!(walked.len() <= 4, "a record is read twice: {walked:?}");
    }
    assert_eq!(walked, [later, third, second, first]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn from_is_included_and_to_is_not(pool: PgPool) {
    let at = noon(&pool).await;
    let earlier = Row::write(at, Some(LEE), "grn:acme/iam/policy/a")
        .insert(&pool)
        .await;
    let later = Row::write(at + 1, Some(LEE), "grn:acme/iam/policy/b")
        .insert(&pool)
        .await;

    let from = Access {
        from: Some(at + 1),
        ..asking()
    };
    assert_eq!(ids(&pool, from).await, [later]);
    let to = Access {
        to: Some(at + 1),
        ..asking()
    };
    assert_eq!(ids(&pool, to).await, [earlier]);
}

/// A write the platform made as part of a change is not a line of its
/// own, and one from before the mark is not either where it names no
/// writer and has a reserved identifier.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_write_that_stands_in_the_log_as_its_change_is_left_out(pool: PgPool) {
    let at = noon(&pool).await;
    Row {
        part_of_change: Some(7),
        ..Row::write(at, Some(LEE), "grn:acme/iam/policy/grant")
    }
    .insert(&pool)
    .await;
    Row::write(at, None, LINK).insert(&pool).await;
    let written_by_somebody = Row::write(at, Some(LEE), LINK).insert(&pool).await;
    let unreserved = Row::write(at, None, "grn:acme/iam/policy/rule")
        .insert(&pool)
        .await;

    assert_eq!(
        ids(&pool, asking()).await,
        [unreserved, written_by_somebody]
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn who_reads_what_a_person_did_and_what_was_done_for_them(pool: PgPool) {
    let at = noon(&pool).await;
    let own = Row::denial(at, LEE, BOT).insert(&pool).await;
    let by_their_bot = Row {
        actor: Some(BOT),
        ..Row::denial(at + 1, LEE, BOT)
    }
    .insert(&pool)
    .await;
    let asked_by_them = Row {
        actor: Some(ORG_BOT),
        askers: &[LEE],
        ..Row::denial(at + 2, ACME, BOT)
    }
    .insert(&pool)
    .await;
    let others = Row::denial(at + 3, KIM, BOT).insert(&pool).await;

    let lee = [LEE.to_owned()];
    let of = |who, who_kind| Access {
        who,
        who_kind,
        ..asking()
    };
    assert_eq!(
        ids(&pool, of(&lee, WhoKind::Any)).await,
        [asked_by_them, by_their_bot, own]
    );
    assert_eq!(ids(&pool, of(&lee, WhoKind::Person)).await, [own]);
    assert_eq!(
        ids(&pool, of(&lee, WhoKind::Bot)).await,
        [asked_by_them, by_their_bot]
    );
    let bot = [BOT.to_owned()];
    assert_eq!(ids(&pool, of(&bot, WhoKind::Any)).await, [by_their_bot]);
    assert_eq!(ids(&pool, of(&[], WhoKind::Person)).await, [others, own]);
    assert_eq!(
        ids(&pool, of(&[], WhoKind::Bot)).await,
        [asked_by_them, by_their_bot]
    );
    assert_eq!(
        read(&pool, asking()).await.records[1].askers,
        [LEE.to_owned()]
    );
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_search_reads_what_names_what_was_found_and_the_names_it_may_read(pool: PgPool) {
    let at = noon(&pool).await;
    let renamed = Row {
        renamed: Some(("Old Name", "Release Rule")),
        ..Row::write(at, Some(KIM), "grn:acme/iam/policy/r")
    }
    .insert(&pool)
    .await;
    let by_lee = Row::denial(at + 1, LEE, BOT).insert(&pool).await;
    let on_the_bot = Row::denial(at + 2, KIM, ORG_BOT).insert(&pool).await;

    let found = [LEE.to_owned(), ORG_BOT.to_owned()];
    let search = |grns, name| Access {
        search: Some(Search { grns, name }),
        ..asking()
    };
    assert_eq!(ids(&pool, search(&found, "")).await, [on_the_bot, by_lee]);
    assert_eq!(ids(&pool, search(&[], "release")).await, [renamed]);
    assert_eq!(ids(&pool, search(&[], "old name")).await, [renamed]);
    // A search that found nothing and may read no name passes nothing.
    assert!(ids(&pool, search(&[], "")).await.is_empty());
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn writes_denials_and_a_denials_action_are_each_asked_for(pool: PgPool) {
    let at = noon(&pool).await;
    let write = Row::write(at, Some(LEE), "grn:acme/iam/policy/a")
        .insert(&pool)
        .await;
    let watch = Row::denial(at + 1, LEE, BOT).insert(&pool).await;
    let read_document = Row {
        action: "doc:document.read",
        ..Row::denial(at + 2, LEE, BOT)
    }
    .insert(&pool)
    .await;

    let writes = Access {
        denials: false,
        ..asking()
    };
    assert_eq!(ids(&pool, writes).await, [write]);
    let denials = Access {
        writes: false,
        ..asking()
    };
    assert_eq!(ids(&pool, denials).await, [read_document, watch]);
    let watching = ["iam:bot.watch".to_owned()];
    let one_action = Access {
        writes: false,
        actions: &watching,
        ..asking()
    };
    assert_eq!(ids(&pool, one_action).await, [watch]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn an_operators_own_questions_are_left_out_and_counted(pool: PgPool) {
    let at = noon(&pool).await;
    let lee = Row::denial(at, LEE, BOT).insert(&pool).await;
    let connector = Row::denial(at + 1, CONNECTOR, BOT).insert(&pool).await;

    let counting = Access {
        count_automatic: true,
        ..asking()
    };
    let left_out = read(&pool, counting).await;
    assert_eq!(left_out.records.len(), 1);
    assert_eq!(left_out.records[0].id, lee);
    assert_eq!(left_out.automatic, Some(1));

    let all = Access {
        automatic: true,
        ..asking()
    };
    assert_eq!(ids(&pool, all).await, [connector, lee]);
    assert_eq!(read(&pool, asking()).await.automatic, None);
}

/// A page, its count and its gap are the organization's alone.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn another_organizations_records_are_neither_read_nor_counted(pool: PgPool) {
    let at = noon(&pool).await;
    let own = Row::write(at, Some(LEE), "grn:acme/iam/policy/a")
        .insert(&pool)
        .await;
    for row in [
        Row::write(at, Some(LEE), "grn:globex/iam/policy/a"),
        Row::denial(at, LEE, BOT),
        Row::denial(at + 1, CONNECTOR, BOT),
    ] {
        Row { org: GLOBEX, ..row }.insert(&pool).await;
    }
    sqlx::query(
        "INSERT INTO audit_records (org_grn, kind, bucket)
         VALUES ($1, 'denial-overflow', $2 / 86400000000)",
    )
    .bind(GLOBEX)
    .bind(at)
    .execute(&pool)
    .await
    .unwrap();

    let page = read(
        &pool,
        Access {
            count_automatic: true,
            ..asking()
        },
    )
    .await;
    assert_eq!(
        page.records
            .iter()
            .map(|record| record.id)
            .collect::<Vec<_>>(),
        [own]
    );
    assert_eq!(page.automatic, Some(0));
    assert!(!page.denials_incomplete);
}

/// What a bot did is not an operator's own question, whoever it did it
/// for.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn what_a_bot_did_is_never_automatic(pool: PgPool) {
    let at = noon(&pool).await;
    let by_a_bot = Row {
        actor: Some(BOT),
        ..Row::denial(at, CONNECTOR, BOT)
    }
    .insert(&pool)
    .await;

    let page = read(
        &pool,
        Access {
            count_automatic: true,
            ..asking()
        },
    )
    .await;
    assert_eq!(page.records.len(), 1);
    assert_eq!(page.records[0].id, by_a_bot);
    assert_eq!(page.automatic, Some(0));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn the_count_of_automatic_lines_stops_at_its_bound(pool: PgPool) {
    sqlx::query(
        "INSERT INTO audit_records (org_grn, kind, service, subject, action, resource, outcome)
         SELECT $1, 'write', 'platform', $2, 'iam:policy.create', 'grn:acme/iam/policy/a',
                'created'
         FROM generate_series(1, $3)",
    )
    .bind(ACME)
    .bind(CONNECTOR)
    .bind(audit::MAX_AUTOMATIC_COUNT + 1)
    .execute(&pool)
    .await
    .unwrap();

    let page = read(
        &pool,
        Access {
            count_automatic: true,
            ..asking()
        },
    )
    .await;
    assert_eq!(page.automatic, Some(audit::MAX_AUTOMATIC_COUNT));
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_record_names_20_people_who_asked_at_the_most(pool: PgPool) {
    let named = |count: i32| {
        sqlx::query(
            "INSERT INTO audit_records (org_grn, kind, service, subject, askers, action,
                                        resource, outcome)
             SELECT $1, 'write', 'platform', $2, array_agg($2 || n), 'iam:policy.create',
                    'grn:acme/iam/policy/a', 'created'
             FROM generate_series(1, $3) AS n",
        )
        .bind(ACME)
        .bind(LEE)
        .bind(count)
    };

    named(20).execute(&pool).await.unwrap();
    let refused = named(21).execute(&pool).await.unwrap_err();
    assert_eq!(
        refused.as_database_error().and_then(|e| e.constraint()),
        Some("audit_records_askers")
    );
}

/// A denial past its retention is in no page, and a write of the same
/// age is.
#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_denial_past_its_retention_is_in_no_page(pool: PgPool) {
    let old = noon(&pool).await - 100 * 86_400_000_000;
    let write = Row::write(old, Some(LEE), "grn:acme/iam/policy/a")
        .insert(&pool)
        .await;
    Row::denial(old, LEE, BOT).insert(&pool).await;

    assert_eq!(ids(&pool, asking()).await, [write]);
}

#[sqlx::test(migrator = "MIGRATIONS")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn a_day_that_counted_denials_it_did_not_keep_is_told_of_its_time_alone(pool: PgPool) {
    let at = noon(&pool).await;
    sqlx::query(
        "INSERT INTO audit_records (org_grn, kind, bucket)
         VALUES ($1, 'denial-overflow', $2 / 86400000000)",
    )
    .bind(ACME)
    .bind(at)
    .execute(&pool)
    .await
    .unwrap();
    let hour = 3_600_000_000;
    let incomplete = |from, to| Access {
        from,
        to,
        ..asking()
    };

    let page = read(&pool, asking()).await;
    assert!(page.denials_incomplete);
    assert!(page.records.is_empty());
    assert!(
        read(&pool, incomplete(Some(at + hour), None))
            .await
            .denials_incomplete
    );
    assert!(
        !read(&pool, incomplete(Some(at + 24 * hour), None))
            .await
            .denials_incomplete
    );
    assert!(
        !read(&pool, incomplete(None, Some(at - 24 * hour)))
            .await
            .denials_incomplete
    );
    let writes = Access {
        denials: false,
        ..asking()
    };
    assert!(!read(&pool, writes).await.denials_incomplete);
}
