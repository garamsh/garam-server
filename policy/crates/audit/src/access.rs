//! The organization's records as its access log asks for them
//! (ADR-0473 decisions 13 and 15): newest first by when each record
//! began, under the log's conditions, before a position.

use sqlx::{PgPool, Row};

use crate::error::Error;
use crate::read::{RETENTION_DAYS, Record, Tied, record};
use crate::undo::undoable_among;

/// The most lines nobody of the organization caused that one count
/// reaches.
pub const MAX_AUTOMATIC_COUNT: i64 = 1000;

/// Whose lines `who` keeps, by the kind of who did them.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum WhoKind {
    /// Either.
    #[default]
    Any,
    /// What a person did, with no bot acting for them.
    Person,
    /// What a bot did.
    Bot,
}

/// What a search by name found.
#[derive(Debug, Clone, Copy)]
pub struct Search<'a> {
    /// The GRNs so named: a record names one as who did it, who asked
    /// for it or what it was done to.
    pub grns: &'a [String],
    /// Text a name the record holds must contain, in any case. Empty
    /// matches no name.
    pub name: &'a str,
}

/// A place in the order: a record stands after it where its
/// `(first_at, id)` is below this one.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Position {
    /// Microseconds since the epoch.
    pub at: i64,
    /// The record's ID.
    pub id: i64,
}

/// One page's question.
#[derive(Debug, Clone, Copy)]
pub struct Access<'a> {
    /// The organization's GRN.
    pub org: &'a str,
    /// The GRNs whose records to keep, as subject, bot or asker; every
    /// record where empty.
    pub who: &'a [String],
    /// Which kind of who.
    pub who_kind: WhoKind,
    /// A search by name, where one was made.
    pub search: Option<Search<'a>>,
    /// Whether rules' writes are asked.
    pub writes: bool,
    /// Whether denials are asked.
    pub denials: bool,
    /// The actions of the denials asked; every action where empty.
    pub actions: &'a [String],
    /// Records that began at this time or later, in microseconds.
    pub from: Option<i64>,
    /// Records that began before this time, in microseconds.
    pub to: Option<i64>,
    /// Whether records nobody of the organization caused are kept.
    pub automatic: bool,
    /// Whether to count those records.
    pub count_automatic: bool,
    /// Where the page begins.
    pub before: Option<Position>,
    /// The most records read.
    pub limit: i64,
    /// What a policy identifier the platform writes under opens with.
    pub reserved: &'a [&'a str],
}

/// What a question reads.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Accessed {
    /// The records, newest first.
    pub records: Vec<Record>,
    /// Whether denials of the time asked were counted and not stored.
    pub denials_incomplete: bool,
    /// How many records under the conditions nobody of the
    /// organization caused, to [`MAX_AUTOMATIC_COUNT`]; none where not
    /// asked.
    pub automatic: Option<i64>,
}

/// The conditions both the page and the count read under. A rule's
/// write stands in the log through the change that made it where it is
/// marked, and one from before the mark where it names no writer and
/// has a reserved identifier.
const CONDITIONS: &str = "
    org_grn = $1
    AND ((kind = 'write' AND $2 AND part_of_change IS NULL
          AND NOT (subject IS NULL AND EXISTS (
              SELECT 1 FROM unnest($3::text[]) AS prefix
              WHERE starts_with(regexp_replace(resource, '^.*/', ''), prefix))))
      OR (kind = 'denial' AND $4
          AND last_at > now() - make_interval(days => $5)
          AND (cardinality($6::text[]) = 0 OR action = ANY($6))))
    AND (cardinality($7::text[]) = 0
         OR subject = ANY($7) OR actor = ANY($7) OR askers && $7)
    AND ($8 <> 'person' OR (actor IS NULL AND subject LIKE 'grn:root/iam/user/%'))
    AND ($8 <> 'bot' OR actor IS NOT NULL OR subject LIKE 'grn:%/iam/bot/%')
    AND ($9::text[] IS NULL
         OR subject = ANY($9) OR actor = ANY($9) OR askers && $9 OR resource = ANY($9)
         OR ($10 <> '' AND (strpos(lower(name_from), lower($10)) > 0
                            OR strpos(lower(name_to), lower($10)) > 0)))
    AND ($11::bigint IS NULL
         OR first_at >= timestamptz 'epoch' + $11 * interval '1 microsecond')
    AND ($12::bigint IS NULL
         OR first_at < timestamptz 'epoch' + $12 * interval '1 microsecond')";

/// A record nobody of the organization caused: an operator's own
/// question, as a cluster's connector asks.
const AUTOMATIC: &str =
    "(actor IS NULL AND subject IS NOT NULL AND subject LIKE 'grn:%/iam/operator/%')";

type Query<'q> = sqlx::query::Query<'q, sqlx::Postgres, sqlx::postgres::PgArguments>;

fn conditions<'q>(query: Query<'q>, asked: &Access<'q>) -> Query<'q> {
    let reserved: Vec<String> = asked.reserved.iter().map(|&p| p.to_owned()).collect();
    query
        .bind(asked.org)
        .bind(asked.writes)
        .bind(reserved)
        .bind(asked.denials)
        .bind(RETENTION_DAYS)
        .bind(asked.actions)
        .bind(asked.who)
        .bind(match asked.who_kind {
            WhoKind::Any => "",
            WhoKind::Person => "person",
            WhoKind::Bot => "bot",
        })
        .bind(asked.search.map(|search| search.grns))
        .bind(asked.search.map_or("", |search| search.name))
        .bind(asked.from)
        .bind(asked.to)
}

/// Reads one page, and the count and the gap that go with it.
pub(crate) async fn access(pool: &PgPool, asked: &Access<'_>) -> Result<Accessed, Error> {
    let page = format!(
        "SELECT id, kind,
                (extract(epoch FROM first_at) * 1000000)::bigint AS first_at,
                (extract(epoch FROM last_at) * 1000000)::bigint AS last_at,
                count, service, subject, actor, action, resource, outcome,
                policy_ids, version_from, version_to, NULL::bigint AS day,
                NULL::text AS asker, NULL::text AS decided_now,
                NULL::text AS decided_applied, name_from, name_to, askers,
                part_of_change, undoes, undone_by
         FROM audit_records
         WHERE {CONDITIONS}
           AND ($13 OR NOT {AUTOMATIC})
           AND ($14::bigint IS NULL
                OR (first_at, id)
                   < (timestamptz 'epoch' + $14 * interval '1 microsecond', $15))
         ORDER BY audit_records.first_at DESC, audit_records.id DESC
         LIMIT $16"
    );
    let rows = conditions(sqlx::query(sqlx::AssertSqlSafe(page)), asked)
        .bind(asked.automatic)
        .bind(asked.before.map(|before| before.at))
        .bind(asked.before.map(|before| before.id))
        .bind(asked.limit)
        .fetch_all(pool)
        .await
        .map_err(Error::Store)?;
    let mut records = rows.iter().map(record).collect::<Result<Vec<_>, _>>()?;
    tie(pool, asked.org, &rows, &mut records).await?;

    let automatic = if asked.count_automatic {
        let count = format!(
            "SELECT count(*) FROM (
                 SELECT 1 FROM audit_records
                 WHERE {CONDITIONS} AND {AUTOMATIC}
                 LIMIT $13) AS counted"
        );
        let row = conditions(sqlx::query(sqlx::AssertSqlSafe(count)), asked)
            .bind(MAX_AUTOMATIC_COUNT)
            .fetch_one(pool)
            .await
            .map_err(Error::Store)?;
        Some(row.try_get(0).map_err(Error::Store)?)
    } else {
        None
    };

    // An overflow record holds the UTC day `bucket` counts.
    let denials_incomplete = asked.denials
        && sqlx::query_scalar::<_, bool>(
            "SELECT EXISTS (
                 SELECT 1 FROM audit_records
                 WHERE org_grn = $1 AND kind = 'denial-overflow'
                   AND last_at > now() - make_interval(days => $2)
                   AND ($3::bigint IS NULL OR (bucket + 1) * 86400000000 > $3)
                   AND ($4::bigint IS NULL OR bucket * 86400000000 < $4))",
        )
        .bind(asked.org)
        .bind(RETENTION_DAYS)
        .bind(asked.from)
        .bind(asked.to)
        .fetch_one(pool)
        .await
        .map_err(Error::Store)?;

    Ok(Accessed {
        records,
        denials_incomplete,
        automatic,
    })
}

/// Fills what undoing says of each record: whether it may be asked, and
/// the record it is tied to.
async fn tie(
    pool: &PgPool,
    org: &str,
    rows: &[sqlx::postgres::PgRow],
    records: &mut [Record],
) -> Result<(), Error> {
    let mut ties = Vec::with_capacity(rows.len());
    for row in rows {
        let undoes: Option<i64> = row.try_get("undoes").map_err(Error::Store)?;
        let undone_by: Option<i64> = row.try_get("undone_by").map_err(Error::Store)?;
        ties.push((undoes, undone_by));
    }
    let wanted: Vec<i64> = ties
        .iter()
        .flat_map(|&(undoes, undone_by)| [undoes, undone_by])
        .flatten()
        .collect();
    let others = sqlx::query(
        "SELECT id, subject, actor, (extract(epoch FROM first_at) * 1000000)::bigint AS at,
                outcome, version_from, version_to
         FROM audit_records
         WHERE org_grn = $1 AND id = ANY($2) AND kind = 'write'",
    )
    .bind(org)
    .bind(&wanted)
    .fetch_all(pool)
    .await
    .map_err(Error::Store)?
    .iter()
    .map(|row| {
        Ok(Tied {
            id: row.try_get("id")?,
            subject: row.try_get("subject")?,
            actor: row.try_get("actor")?,
            at: row.try_get("at")?,
            outcome: row.try_get("outcome")?,
            version_from: row.try_get("version_from")?,
            version_to: row.try_get("version_to")?,
        })
    })
    .collect::<Result<Vec<_>, sqlx::Error>>()
    .map_err(Error::Store)?;
    let ids: Vec<i64> = records.iter().map(|record| record.id).collect();
    let mut connection = pool.acquire().await.map_err(Error::Store)?;
    let undoable = undoable_among(&mut connection, org, &ids).await?;
    let other = |id: Option<i64>| id.and_then(|id| others.iter().find(|one| one.id == id).cloned());
    for (record, (undoes, undone_by)) in records.iter_mut().zip(ties) {
        record.undoable = undoable.contains(&record.id);
        record.undoes = other(undoes);
        record.undone_by = other(undone_by);
    }
    Ok(())
}
