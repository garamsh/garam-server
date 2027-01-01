use std::collections::{BTreeSet, HashMap, HashSet};
use std::sync::{Mutex, PoisonError};

use cedar_policy::EntityUid;
use decision::{
    BatchSource, Cause, Engine, EntityRef, EntitySlice, EntitySource, OrgGrn, entity_uid,
};
use serde_json::Value;
use sqlx::types::Json;
use sqlx::{Connection, PgConnection, PgExecutor, PgPool, Postgres, Row, Transaction};

use crate::change::{EntityChange, Parsed};
use crate::error::Error;

mod org_carried;
mod org_lock;

pub use org_carried::carried_on;
pub use org_lock::hold_orgs;

/// How many changes of a batch took effect.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Applied {
    /// Changes that were written.
    pub written: usize,
    /// Changes dropped, the store holding this sequence or a later one.
    pub dropped: usize,
}

/// The entity store in the service's own database.
#[derive(Debug, Clone)]
pub struct EntityStore {
    pool: PgPool,
    engine: Engine,
}

impl EntityStore {
    /// A store over this pool, parsing what it reads with this engine.
    pub fn new(pool: PgPool, engine: Engine) -> Self {
        Self { pool, engine }
    }

    /// Writes a batch in one transaction. A change at or below the
    /// stored sequence is dropped, so a replayed or reordered delivery
    /// changes nothing. The transaction holds the lock of every
    /// organization the changes are of, before them or after.
    pub async fn apply(&self, changes: &[EntityChange]) -> Result<Applied, Error> {
        let mut transaction = self.begin(changes).await?;
        let mut applied = Applied {
            written: 0,
            dropped: 0,
        };
        for change in changes {
            if write(&mut transaction, change).await? {
                applied.written += 1;
            } else {
                applied.dropped += 1;
            }
        }
        transaction.commit().await.map_err(Error::Store)?;
        Ok(applied)
    }

    /// Begins a transaction that holds the lock of every organization
    /// `changes` are of. What is stored of an entity can name one that
    /// its change does not, so it is read under the locks, and all are
    /// taken again where it did.
    async fn begin(
        &self,
        changes: &[EntityChange],
    ) -> Result<Transaction<'static, Postgres>, Error> {
        let mut orgs: BTreeSet<OrgGrn> = changes.iter().flat_map(EntityChange::orgs).collect();
        loop {
            let mut transaction = self.pool.begin().await.map_err(Error::Store)?;
            hold_orgs(&mut transaction, &orgs).await?;
            let held = orgs.len();
            orgs.extend(stored_orgs(&mut transaction, changes).await?);
            if orgs.len() == held {
                return Ok(transaction);
            }
        }
    }

    /// Reads the entities of `named` and everything each reaches, on
    /// the connection of a transaction.
    pub async fn hold_on(
        &self,
        connection: &mut PgConnection,
        named: &[EntityUid],
    ) -> Result<Held, Error> {
        self.read_held(connection, named).await
    }

    /// What the store would hold of `named` and everything each reaches
    /// with `changes` written. They are written within the transaction
    /// of `connection` and undone before it answers.
    pub async fn hold_proposed(
        &self,
        connection: &mut PgConnection,
        changes: &[EntityChange],
        named: &[EntityUid],
    ) -> Result<Held, Error> {
        let mut savepoint = connection.begin().await.map_err(Error::Store)?;
        for change in changes {
            write(&mut savepoint, change).await?;
        }
        let held = self.read_held(&mut *savepoint, named).await?;
        savepoint.rollback().await.map_err(Error::Store)?;
        Ok(held)
    }

    /// Reads the entities of `named` and everything each reaches, in one
    /// statement however many are named.
    async fn read_held(
        &self,
        connection: impl PgExecutor<'_>,
        named: &[EntityUid],
    ) -> Result<Held, Error> {
        let named: HashSet<Key> = named.iter().map(key).collect();
        let mut held = Held {
            engine: self.engine.clone(),
            found: HashMap::new(),
            named,
            parsed: Mutex::default(),
        };
        if held.named.is_empty() {
            return Ok(held);
        }
        let (types, ids): (Vec<&str>, Vec<&str>) = held
            .named
            .iter()
            .map(|(entity_type, id)| (entity_type.as_str(), id.as_str()))
            .unzip();
        let rows = sqlx::query(
            // Each step looks the keys it holds up one at a time: a join
            // the planner may hash reads both tables whole, so one
            // question would cost in proportion to every organization's
            // entities. `OFFSET 0` keeps the subquery from being joined so.
            "WITH RECURSIVE reached (entity_type, entity_id) AS (
                 SELECT * FROM unnest($1::text[], $2::text[])
                 UNION
                 SELECT next.target_type, next.target_id
                 FROM reached
                 CROSS JOIN LATERAL (
                     SELECT target_type, target_id
                     FROM entity_references
                     WHERE entity_references.entity_type = reached.entity_type
                       AND entity_references.entity_id = reached.entity_id
                     OFFSET 0
                 ) next
             )
             SELECT found.entity_type, found.entity_id, found.document,
                    named.types, named.ids
             FROM reached
             CROSS JOIN LATERAL (
                 SELECT entity_type, entity_id, document
                 FROM entities
                 WHERE entities.entity_type = reached.entity_type
                   AND entities.entity_id = reached.entity_id
                 OFFSET 0
             ) found
             CROSS JOIN LATERAL (
                 SELECT coalesce(array_agg(target_type), '{}') AS types,
                        coalesce(array_agg(target_id), '{}') AS ids
                 FROM entity_references
                 WHERE entity_references.entity_type = reached.entity_type
                   AND entity_references.entity_id = reached.entity_id
             ) named
             WHERE found.document IS NOT NULL",
        )
        .bind(&types)
        .bind(&ids)
        .fetch_all(connection)
        .await
        .map_err(Error::Store)?;

        for row in rows {
            let read = |name: &str| row.try_get::<String, _>(name).map_err(Error::Store);
            let of = |name: &str| row.try_get::<Vec<String>, _>(name).map_err(Error::Store);
            let document: Json<Value> = row.try_get("document").map_err(Error::Store)?;
            held.found.insert(
                (read("entity_type")?, read("entity_id")?),
                Found {
                    document: document.0,
                    reaches: of("types")?.into_iter().zip(of("ids")?).collect(),
                },
            );
        }
        Ok(held)
    }

    /// Reads the principal, the resource and everything each reaches.
    pub async fn read_slice(
        &self,
        principal: &EntityUid,
        resource: &EntityUid,
    ) -> Result<EntitySlice, Error> {
        self.read_held(&self.pool, &[principal.clone(), resource.clone()])
            .await?
            .take(principal, resource)
    }
}

impl EntitySource for EntityStore {
    async fn slice(
        &self,
        principal: &EntityUid,
        resource: &EntityUid,
    ) -> Result<EntitySlice, Cause> {
        self.read_slice(principal, resource)
            .await
            .map_err(Cause::from)
    }
}

impl BatchSource for EntityStore {
    type Held = Held;

    async fn hold(&self, named: &[EntityUid]) -> Result<Held, Cause> {
        self.read_held(&self.pool, named).await.map_err(Cause::from)
    }
}

/// An entity's type and identifier, as the tables key it.
type Key = (String, String);

fn key(uid: &EntityUid) -> Key {
    (uid.type_name().to_string(), uid.id().unescaped().to_owned())
}

#[derive(Debug)]
struct Found {
    document: Value,
    reaches: Vec<Key>,
}

/// Entities one statement read. A slice of it holds what its principal
/// and its resource reach and nothing another question named.
#[derive(Debug)]
pub struct Held {
    engine: Engine,
    named: HashSet<Key>,
    found: HashMap<Key, Found>,
    /// The slices already parsed, by principal and resource: a batch
    /// asks several actions of one pair. They go with what was read.
    parsed: Mutex<HashMap<(Key, Key), EntitySlice>>,
}

impl Held {
    fn take(&self, principal: &EntityUid, resource: &EntityUid) -> Result<EntitySlice, Error> {
        let pair = (key(principal), key(resource));
        let parsed = || self.parsed.lock().unwrap_or_else(PoisonError::into_inner);
        if let Some(slice) = parsed().get(&pair) {
            return Ok(slice.clone());
        }
        let slice = self.parse(&pair.0, &pair.1)?;
        parsed().insert(pair, slice.clone());
        Ok(slice)
    }

    fn parse(&self, principal: &Key, resource: &Key) -> Result<EntitySlice, Error> {
        let mut documents = Vec::new();
        let mut reached = HashSet::new();
        let mut next = vec![principal.clone(), resource.clone()];
        // One that was not read is not one the store does not hold.
        if !next.iter().all(|key| self.named.contains(key)) {
            return Err(Error::NotNamed);
        }
        while let Some(key) = next.pop() {
            if let Some(found) = self.found.get(&key)
                && reached.insert(key)
            {
                documents.push(found.document.clone());
                next.extend(found.reaches.iter().cloned());
            }
        }
        let org = self
            .found
            .get(resource)
            .and_then(|found| found.document.pointer("/attrs/org/__entity/id"))
            .and_then(Value::as_str)
            .map(OrgGrn::new);
        keep_live_parents(&mut documents);
        let entities = self
            .engine
            .entities(Value::Array(documents))
            .map_err(Error::Stored)?;
        Ok(EntitySlice { entities, org })
    }
}

impl EntitySource for Held {
    async fn slice(
        &self,
        principal: &EntityUid,
        resource: &EntityUid,
    ) -> Result<EntitySlice, Cause> {
        self.take(principal, resource).map_err(Cause::from)
    }
}

/// Drops every parent with no row here. Cedar honours a parent that has
/// no entity, and a deleted team stays named by its members' documents
/// until each owner rewrites them, so a membership ends when its group
/// does, whatever an outbox delivers next (ADR-0137, ADR-0138).
fn keep_live_parents(documents: &mut [Value]) {
    let live: HashSet<Value> = documents
        .iter()
        .filter_map(|document| document.get("uid").cloned())
        .collect();
    for document in documents {
        if let Some(Value::Array(parents)) = document.get_mut("parents") {
            parents.retain(|parent| live.contains(parent));
        }
    }
}

/// The organizations of what is stored of the changed entities.
async fn stored_orgs(
    transaction: &mut Transaction<'_, Postgres>,
    changes: &[EntityChange],
) -> Result<Vec<OrgGrn>, Error> {
    let (types, ids): (Vec<String>, Vec<String>) =
        changes.iter().map(|change| key(&change.uid)).unzip();
    let targets: Vec<(String, String)> = sqlx::query_as(
        "SELECT DISTINCT target_type, target_id
         FROM unnest($1::text[], $2::text[]) AS changed (entity_type, entity_id)
         JOIN entity_references USING (entity_type, entity_id)",
    )
    .bind(&types)
    .bind(&ids)
    .fetch_all(&mut **transaction)
    .await
    .map_err(Error::Store)?;
    targets
        .into_iter()
        .map(|(entity_type, id)| {
            let target = entity_uid(EntityRef {
                entity_type: &entity_type,
                id: &id,
            });
            target.map(|uid| OrgGrn::of(&uid)).map_err(Error::Reference)
        })
        .filter_map(Result::transpose)
        .collect()
}

/// Writes one change, answering whether it took effect.
async fn write(
    transaction: &mut Transaction<'_, Postgres>,
    change: &EntityChange,
) -> Result<bool, Error> {
    let entity_type = change.uid.type_name().to_string();
    let entity_id = change.uid.id().unescaped();
    let (document, references): (Option<&Value>, &[EntityUid]) = match &change.operation {
        Parsed::Upsert {
            document,
            references,
        } => (Some(document), references),
        Parsed::Delete => (None, &[]),
    };
    let written = sqlx::query(
        "INSERT INTO entities (entity_type, entity_id, sequence, document)
         VALUES ($1, $2, $3, $4)
         ON CONFLICT (entity_type, entity_id) DO UPDATE
           SET sequence = EXCLUDED.sequence, document = EXCLUDED.document
           WHERE entities.sequence < EXCLUDED.sequence",
    )
    .bind(&entity_type)
    .bind(entity_id)
    .bind(change.sequence)
    .bind(document.map(Json))
    .execute(&mut **transaction)
    .await
    .map_err(Error::Store)?;
    if written.rows_affected() == 0 {
        return Ok(false);
    }
    sqlx::query("DELETE FROM entity_references WHERE entity_type = $1 AND entity_id = $2")
        .bind(&entity_type)
        .bind(entity_id)
        .execute(&mut **transaction)
        .await
        .map_err(Error::Store)?;
    for target in references {
        sqlx::query(
            "INSERT INTO entity_references (entity_type, entity_id, target_type, target_id)
             VALUES ($1, $2, $3, $4)
             ON CONFLICT DO NOTHING",
        )
        .bind(&entity_type)
        .bind(entity_id)
        .bind(target.type_name().to_string())
        .bind(target.id().unescaped())
        .execute(&mut **transaction)
        .await
        .map_err(Error::Store)?;
    }
    Ok(true)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn held(named: &[&EntityUid]) -> Held {
        let found = named.iter().map(|uid| {
            let (entity_type, id) = key(uid);
            let document = serde_json::json!({
                "uid": {"type": entity_type, "id": id},
                "attrs": {},
                "parents": [],
            });
            let found = Found {
                document,
                reaches: Vec::new(),
            };
            (key(uid), found)
        });
        Held {
            engine: Engine::load().unwrap(),
            named: named.iter().copied().map(key).collect(),
            found: found.collect(),
            parsed: Mutex::default(),
        }
    }

    #[test]
    fn one_subject_and_resource_are_parsed_once_and_answer_no_other_pair() {
        let uid = |id: &str| -> EntityUid {
            format!("Iam::User::\"grn:acme/iam/user/{id}\"")
                .parse()
                .unwrap()
        };
        let (lee, kim, noa) = (uid("lee"), uid("kim"), uid("noa"));
        let held = held(&[&lee, &kim, &noa]);

        let first = held.take(&lee, &noa).unwrap();
        let again = held.take(&lee, &noa).unwrap();
        let other = held.take(&kim, &noa).unwrap();

        assert!(std::ptr::eq(
            first.entities.get(&lee).unwrap(),
            again.entities.get(&lee).unwrap()
        ));
        assert!(other.entities.get(&kim).is_some());
        assert!(other.entities.get(&lee).is_none());
    }
}
