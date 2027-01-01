//! Every table of the policy service's database says what an
//! organization's download has of it (ADR-0479 decision 3), as the
//! platform's list does. Against Postgres: `make -C policy stack-up
//! suites`.

#![cfg(test)]

use sqlx::PgPool;

/// What the download has of a table.
#[derive(Clone, Copy)]
enum CompanyData {
    /// The part of the file it is in, and the column that tells the rows
    /// that are out apart, where the table holds both.
    In(&'static str),
    /// Why the table is out.
    Out(&'static str),
}

use CompanyData::{In, Out};

const LIST: &[(&str, CompanyData)] = &[
    ("audit_records", In("records")),
    (
        "audit_trials",
        Out("what a change of the rules would have decided, not what was done"),
    ),
    (
        "entities",
        Out("a copy of what the platform keeps, which is in by the platform's list"),
    ),
    ("entity_references", Out("an index of entities")),
    (
        "org_carried",
        Out("how far the platform told this service, and nothing of the organization"),
    ),
    // org_grn: a policy of no organization is garam's own, and is out.
    ("policies", In("organization")),
    // policy_grn: the versions follow their policy.
    ("policy_versions", In("organization")),
];

/// What the list says wrongly of the tables there are, a line for what
/// to write. A bytea column of a table that is in is named here too, and
/// there is none.
fn unsaid(
    list: &[(&str, CompanyData)],
    tables: &[String],
    bytea: &[(String, String)],
) -> Vec<String> {
    let listed = |name: &str| list.iter().filter(|(t, _)| *t == name).count();
    let mut wrong = Vec::new();
    for table in tables {
        if listed(table) != 1 {
            wrong.push(format!(
                "{table}: give it one line in LIST, In(part) or Out(reason)"
            ));
        }
    }
    for (table, data) in list {
        if !tables.iter().any(|t| t == table) {
            wrong.push(format!("{table}: the table is gone, take its line out"));
        }
        match data {
            In(part) if !["organization", "records"].contains(part) => {
                wrong.push(format!("{table}: {part} is no part of the file"));
            }
            Out("") => wrong.push(format!("{table}: Out gives no reason")),
            _ => {}
        }
    }
    for (table, column) in bytea {
        if list.iter().any(|(t, d)| t == table && matches!(d, In(_))) {
            wrong.push(format!(
                "{table}: say of the bytea column {column} whether it is in the file, which this list cannot say yet"
            ));
        }
    }
    wrong
}

#[sqlx::test(migrations = "../../migrations")]
#[ignore = "needs Postgres: make -C policy stack-up suites"]
async fn every_table_says_whether_a_companys_data_has_it(pool: PgPool) {
    let tables: Vec<String> = sqlx::query_scalar(
        "SELECT tablename::text FROM pg_tables
         WHERE schemaname = 'public' AND tablename <> '_sqlx_migrations'",
    )
    .fetch_all(&pool)
    .await
    .unwrap();
    let bytea: Vec<(String, String)> = sqlx::query_as(
        "SELECT table_name::text, column_name::text FROM information_schema.columns
         WHERE table_schema = 'public' AND data_type = 'bytea'
           AND table_name <> '_sqlx_migrations'",
    )
    .fetch_all(&pool)
    .await
    .unwrap();

    assert_eq!(unsaid(LIST, &tables, &bytea), Vec::<String>::new());
}

#[test]
fn the_list_says_what_to_write() {
    let tables = ["a".to_owned(), "b".to_owned()];
    let list = [("a", In("tasks")), ("gone", Out(""))];
    let bytea = [("a".to_owned(), "body".to_owned())];

    let wrong = unsaid(&list, &tables, &bytea);

    for want in [
        "b: give it one line",
        "a: tasks is no part",
        "gone: the table is gone",
        "gone: Out gives no reason",
        "a: say of the bytea column body",
    ] {
        assert!(
            wrong.iter().any(|w| w.starts_with(want)),
            "{want}: {wrong:?}"
        );
    }
    assert_eq!(wrong.len(), 5, "{wrong:?}");
}
