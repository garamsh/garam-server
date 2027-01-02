use std::collections::BTreeMap;

use manifest::Manifests;

use crate::outside::Registration;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::{Map, Value};

use crate::proto;
use crate::proto::entity_change::Operation;
use crate::status::ServiceError;

/// The semantic AuthZEN 1.0 §7.1.2.1 makes the default, and the one
/// this binding serves.
const EXECUTE_ALL: &str = "execute_all";

/// The entity type a caller sends to have the GRN's own type read.
const GRN_TYPE: &str = "grn";

/// The key of a context that names the actor, which is read here and
/// never reaches the schema (ADR-0366).
const ACTOR: &str = "actor";

/// Reads a body as the request its route takes.
pub(super) fn read<T: DeserializeOwned>(body: &[u8]) -> Result<T, ServiceError> {
    serde_json::from_slice(body).map_err(|error| ServiceError::Malformed(error.to_string()))
}

/// An entity as AuthZEN names it. An absent `type` or `id` reads as
/// empty, as an unset protobuf string does, so both transports refuse
/// it in the same place.
#[derive(Debug, Default, Deserialize)]
struct Entity {
    #[serde(default)]
    r#type: String,
    #[serde(default)]
    id: String,
    properties: Option<Map<String, Value>>,
}

/// The bot acting for the subject, as `context.actor` carries it
/// (sandbox-capabilities 1.0.0-rc.5): an AuthZEN entity built from the
/// outermost `act` of the caller's token, whose one property is that
/// `act`'s `iss`.
#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct Actor {
    #[serde(default)]
    r#type: String,
    #[serde(default)]
    id: String,
    properties: Option<ActorProperties>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct ActorProperties {
    iss: Option<String>,
}

#[derive(Debug, Default, Deserialize)]
struct Action {
    #[serde(default)]
    name: String,
    properties: Option<Map<String, Value>>,
}

/// One access evaluation: a request's body, or one entry of its
/// `evaluations`.
#[derive(Debug, Default, Deserialize)]
pub(super) struct Evaluation {
    subject: Option<Entity>,
    action: Option<Action>,
    resource: Option<Entity>,
    context: Option<Map<String, Value>>,
    /// Whether the question is a probe, not recorded when denied
    /// (ADR-0148): a field this binding adds beside AuthZEN's.
    probe: Option<bool>,
}

/// AuthZEN's request of the Access Evaluations API.
#[derive(Debug, Default, Deserialize)]
pub(super) struct Evaluations {
    subject: Option<Entity>,
    action: Option<Action>,
    resource: Option<Entity>,
    context: Option<Map<String, Value>>,
    probe: Option<bool>,
    options: Option<Options>,
    evaluations: Option<Vec<Evaluation>>,
}

#[derive(Debug, Default, Deserialize)]
struct Options {
    evaluations_semantic: Option<String>,
}

impl Evaluation {
    pub(super) fn into_proto(
        mut self,
        names: &Names<'_>,
    ) -> Result<proto::EvaluateRequest, ServiceError> {
        let actor = actor_of(&mut self.context)?;
        Ok(proto::EvaluateRequest {
            subject: subject(self.subject, names)?,
            context: context(self.context, self.action.as_ref(), names)?,
            action: action(self.action, names)?,
            resource: resource(self.resource, names)?,
            read: 0,
            probe: self.probe.unwrap_or_default(),
            without_permits: false,
            actor,
            asked_before: String::new(),
        })
    }
}

impl Evaluations {
    pub(super) fn into_proto(
        mut self,
        names: &Names<'_>,
    ) -> Result<proto::EvaluationsRequest, ServiceError> {
        let semantic = self
            .options
            .and_then(|options| options.evaluations_semantic)
            .unwrap_or_else(|| EXECUTE_ALL.to_owned());
        if semantic != EXECUTE_ALL {
            return Err(ServiceError::Malformed(format!(
                "only the {EXECUTE_ALL} evaluations_semantic is served"
            )));
        }
        let evaluations = self
            .evaluations
            .unwrap_or_default()
            .into_iter()
            .map(|mut entry| {
                let actor = actor_of(&mut entry.context)?;
                Ok(proto::Evaluation {
                    subject: subject(entry.subject, names)?,
                    context: context(entry.context, entry.action.as_ref(), names)?,
                    action: action(entry.action, names)?,
                    resource: resource(entry.resource, names)?,
                    probe: entry.probe,
                    without_permits: None,
                    actor,
                })
            })
            .collect::<Result<_, ServiceError>>()?;
        let actor = actor_of(&mut self.context)?;
        Ok(proto::EvaluationsRequest {
            subject: subject(self.subject, names)?,
            context: context(self.context, self.action.as_ref(), names)?,
            action: action(self.action, names)?,
            resource: resource(self.resource, names)?,
            read: 0,
            evaluations,
            probe: self.probe.unwrap_or_default(),
            without_permits: false,
            actor,
        })
    }
}

/// How a body's names are read: through the manifests, and for a
/// registered outside service also as that service names them
/// (ADR-0348): `caller` and `sandbox` for `Sandbox::Caller` and
/// `Sandbox::Sandbox`, `sandbox.wake` for `sandbox:sandbox.wake`, and what
/// an action's `properties` carry as context.
pub(super) struct Names<'a> {
    pub(super) manifests: &'a Manifests,
    pub(super) outside: Option<&'a Registration>,
}

impl Names<'_> {
    fn entity_type(&self, kind: String, id: &str) -> Result<String, ServiceError> {
        if let Some(registration) = self.outside
            && !kind.contains("::")
            && kind != GRN_TYPE
            && let Some(full) = self
                .manifests
                .entity_type_named(registration.service(), &kind)
        {
            return Ok(full.to_owned());
        }
        type_of(kind, id, self.manifests)
    }
}

/// A subject carries no properties: they are the grounds a decision
/// reads for itself, and the contract has no field for them. An
/// outside service's are its own description of the caller, which no
/// decision reads, and are dropped.
fn subject(
    subject: Option<Entity>,
    names: &Names<'_>,
) -> Result<Option<proto::Subject>, ServiceError> {
    subject
        .map(|subject| {
            if names.outside.is_none() {
                refuse_properties(subject.properties.as_ref(), "subject properties")?;
            }
            Ok(proto::Subject {
                r#type: names.entity_type(subject.r#type, &subject.id)?,
                id: subject.id,
            })
        })
        .transpose()
}

fn action(
    action: Option<Action>,
    names: &Names<'_>,
) -> Result<Option<proto::Action>, ServiceError> {
    action
        .map(|action| {
            let name = match names.outside {
                Some(registration) if !action.name.contains(':') => {
                    // An id holds one dot, so a verb's own dots are
                    // hyphens: `sandbox.file.read` is `sandbox.file-read`.
                    let id = match action.name.split_once('.') {
                        Some((kind, verb)) => format!("{kind}.{}", verb.replace('.', "-")),
                        None => action.name,
                    };
                    format!("{}:{id}", registration.service())
                }
                Some(_) => action.name,
                None => {
                    refuse_properties(action.properties.as_ref(), "action properties")?;
                    action.name
                }
            };
            Ok(proto::Action { name })
        })
        .transpose()
}

/// The context of a question: what it states, and for an outside
/// service the action's properties beside it, which is where AuthZEN
/// puts a file's path or a port. An action's property named `actor` is
/// refused: the actor is the context's alone, and a property would
/// otherwise stand in the context once the actor is taken out of it.
fn context(
    context: Option<Map<String, Value>>,
    action: Option<&Action>,
    names: &Names<'_>,
) -> Result<Option<prost_types::Struct>, ServiceError> {
    if names.outside.is_none() {
        return Ok(context.map(structure));
    }
    let mut merged = context.unwrap_or_default();
    let properties = action.and_then(|a| a.properties.as_ref());
    if properties.is_some_and(|properties| properties.contains_key(ACTOR)) {
        return Err(ServiceError::Grounds("an action property named actor"));
    }
    for (key, value) in properties.into_iter().flatten() {
        merged.entry(key.clone()).or_insert_with(|| value.clone());
    }
    Ok((!merged.is_empty()).then(|| structure(merged)))
}

/// Takes the actor out of a context, before anything reads the rest,
/// into the contract's own field: the schema declares no `actor`, and
/// Cedar's context never holds one (ADR-0366). Its form is refused
/// here; what it names, by the service.
fn actor_of(
    context: &mut Option<Map<String, Value>>,
) -> Result<Option<proto::Actor>, ServiceError> {
    let Some(value) = context.as_mut().and_then(|context| context.remove(ACTOR)) else {
        return Ok(None);
    };
    let actor: Actor = serde_json::from_value(value)
        .map_err(|error| ServiceError::Malformed(format!("context.actor: {error}")))?;
    Ok(Some(proto::Actor {
        r#type: actor.r#type,
        id: actor.id,
        iss: actor
            .properties
            .and_then(|properties| properties.iss)
            .unwrap_or_default(),
    }))
}

fn refuse_properties(
    properties: Option<&Map<String, Value>>,
    what: &'static str,
) -> Result<(), ServiceError> {
    match properties {
        Some(properties) if !properties.is_empty() => Err(ServiceError::Grounds(what)),
        _ => Ok(()),
    }
}

fn resource(
    resource: Option<Entity>,
    names: &Names<'_>,
) -> Result<Option<proto::Resource>, ServiceError> {
    resource
        .map(|resource| {
            Ok(proto::Resource {
                r#type: names.entity_type(resource.r#type, &resource.id)?,
                id: resource.id,
                properties: resource.properties.map(structure),
            })
        })
        .transpose()
}

/// The type `grn` stands for whichever entity type the id's service
/// and last type segment name through the manifests, so a caller that
/// does not parse a GRN need not know it (ADR-0149 item 2). Any other
/// type is a Cedar type name and passes as sent.
fn type_of(kind: String, id: &str, manifests: &Manifests) -> Result<String, ServiceError> {
    if kind != GRN_TYPE {
        return Ok(kind);
    }
    manifests
        .entity_type_of_grn(id)
        .map(str::to_owned)
        .map_err(|error| ServiceError::Malformed(error.to_string()))
}

fn structure(object: Map<String, Value>) -> prost_types::Struct {
    prost_types::Struct {
        fields: object
            .into_iter()
            .map(|(name, value)| (name, value_of(value)))
            .collect::<BTreeMap<_, _>>(),
    }
}

fn value_of(value: Value) -> prost_types::Value {
    use prost_types::value::Kind;
    let kind = match value {
        Value::Null => Kind::NullValue(0),
        Value::Bool(flag) => Kind::BoolValue(flag),
        Value::Number(number) => Kind::NumberValue(number.as_f64().unwrap_or_default()),
        Value::String(text) => Kind::StringValue(text),
        Value::Array(items) => Kind::ListValue(prost_types::ListValue {
            values: items.into_iter().map(value_of).collect(),
        }),
        Value::Object(object) => Kind::StructValue(structure(object)),
    };
    prost_types::Value { kind: Some(kind) }
}

/// AuthZEN's Decision (§5.5), with the reasons the gRPC answer carries
/// under `context`.
#[derive(Debug, Serialize)]
pub(super) struct Decision {
    decision: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    context: Option<Context>,
}

#[derive(Debug, Serialize)]
struct Context {
    reasons: Vec<Reason>,
}

/// A reason names its policy, or its error, and omits what is empty.
#[derive(Debug, Serialize)]
struct Reason {
    #[serde(skip_serializing_if = "String::is_empty")]
    policy_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

impl From<&proto::EvaluateResponse> for Decision {
    fn from(answer: &proto::EvaluateResponse) -> Self {
        Self {
            decision: answer.decision,
            context: answer.context.as_ref().map(|context| Context {
                reasons: context
                    .reasons
                    .iter()
                    .map(|reason| Reason {
                        policy_id: reason.policy_id.clone(),
                        error: reason.error.clone(),
                    })
                    .collect(),
            }),
        }
    }
}

/// AuthZEN's response of the Access Evaluations API (§7.2).
#[derive(Debug, Serialize)]
pub(super) struct Decisions {
    evaluations: Vec<Decision>,
}

impl From<&proto::EvaluationsResponse> for Decisions {
    fn from(answers: &proto::EvaluationsResponse) -> Self {
        Self {
            evaluations: answers.evaluations.iter().map(Decision::from).collect(),
        }
    }
}

/// AuthZEN's Policy Decision Point metadata (§9.1.1), naming the two
/// endpoints this binding serves.
#[derive(Debug, Serialize)]
pub(super) struct Metadata {
    pub(super) policy_decision_point: String,
    pub(super) access_evaluation_endpoint: String,
    pub(super) access_evaluations_endpoint: String,
}

/// The JSON form of `ApplyEntityChangesRequest`.
#[derive(Debug, Default, Deserialize)]
pub(super) struct Changes {
    changes: Option<Vec<Change>>,
}

#[derive(Debug, Deserialize)]
struct Change {
    entity: Option<EntityRef>,
    #[serde(default, deserialize_with = "int64")]
    sequence: i64,
    upsert: Option<Upsert>,
    delete: Option<Delete>,
}

#[derive(Debug, Deserialize)]
struct EntityRef {
    #[serde(default)]
    r#type: String,
    #[serde(default)]
    id: String,
}

#[derive(Debug, Default, Deserialize)]
struct Upsert {
    org: Option<EntityRef>,
    members: Option<EntityRef>,
    parents: Option<Vec<EntityRef>>,
    operations: Option<Vec<String>>,
    owner: Option<EntityRef>,
    author: Option<EntityRef>,
}

#[derive(Debug, Default, Deserialize)]
struct Delete {}

/// An `int64` in protobuf's JSON form is a string, and a number is
/// accepted too.
fn int64<'de, D: Deserializer<'de>>(deserializer: D) -> Result<i64, D::Error> {
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Int64 {
        Number(i64),
        Text(String),
    }
    match Int64::deserialize(deserializer)? {
        Int64::Number(number) => Ok(number),
        Int64::Text(text) => text.parse().map_err(serde::de::Error::custom),
    }
}

fn entity_ref(
    reference: EntityRef,
    manifests: &Manifests,
) -> Result<proto::EntityRef, ServiceError> {
    Ok(proto::EntityRef {
        r#type: type_of(reference.r#type, &reference.id, manifests)?,
        id: reference.id,
    })
}

fn entity_refs(
    references: Option<Vec<EntityRef>>,
    manifests: &Manifests,
) -> Result<Vec<proto::EntityRef>, ServiceError> {
    references
        .unwrap_or_default()
        .into_iter()
        .map(|reference| entity_ref(reference, manifests))
        .collect()
}

impl Changes {
    pub(super) fn into_proto(
        self,
        manifests: &Manifests,
    ) -> Result<proto::ApplyEntityChangesRequest, ServiceError> {
        let changes = self
            .changes
            .unwrap_or_default()
            .into_iter()
            .map(|change| {
                let operation = match (change.upsert, change.delete) {
                    (Some(_), Some(_)) => {
                        return Err(ServiceError::Malformed(
                            "a change is an upsert or a delete, not both".to_owned(),
                        ));
                    }
                    (Some(upsert), None) => Some(Operation::Upsert(proto::EntityUpsert {
                        org: upsert
                            .org
                            .map(|reference| entity_ref(reference, manifests))
                            .transpose()?,
                        members: upsert
                            .members
                            .map(|reference| entity_ref(reference, manifests))
                            .transpose()?,
                        parents: entity_refs(upsert.parents, manifests)?,
                        operations: upsert.operations.unwrap_or_default(),
                        owner: upsert
                            .owner
                            .map(|reference| entity_ref(reference, manifests))
                            .transpose()?,
                        author: upsert
                            .author
                            .map(|reference| entity_ref(reference, manifests))
                            .transpose()?,
                    })),
                    (None, Some(Delete {})) => Some(Operation::Delete(proto::EntityDelete {})),
                    (None, None) => None,
                };
                Ok(proto::EntityChange {
                    entity: change
                        .entity
                        .map(|reference| entity_ref(reference, manifests))
                        .transpose()?,
                    sequence: change.sequence,
                    operation,
                })
            })
            .collect::<Result<_, ServiceError>>()?;
        Ok(proto::ApplyEntityChangesRequest { changes })
    }
}

/// The JSON form of `ApplyEntityChangesResponse`.
#[derive(Debug, Serialize)]
pub(super) struct Applied {
    written: u32,
    dropped: u32,
    refusals: Vec<Refusal>,
}

#[derive(Debug, Serialize)]
struct Refusal {
    index: u32,
    error: String,
}

impl From<&proto::ApplyEntityChangesResponse> for Applied {
    fn from(applied: &proto::ApplyEntityChangesResponse) -> Self {
        Self {
            written: applied.written,
            dropped: applied.dropped,
            refusals: applied
                .refusals
                .iter()
                .map(|refusal| Refusal {
                    index: refusal.index,
                    error: refusal.error.clone(),
                })
                .collect(),
        }
    }
}

#[cfg(test)]
mod tests {
    use manifest::Manifests;
    use serde_json::json;

    use super::*;

    /// The example of sandbox-capabilities 1.0.0-rc.5's node API, as
    /// the spec writes it.
    const SPEC_EXAMPLE: &str = r#"{"context": {"actor": {"type": "bot", "id": "<act.sub>", "properties": {"iss": "<act.iss>"}}}}"#;

    fn proto_of(body: &str) -> Result<proto::EvaluateRequest, ServiceError> {
        let manifests = Manifests::load().unwrap();
        let names = Names {
            manifests: &manifests,
            outside: None,
        };
        read::<Evaluation>(body.as_bytes())?.into_proto(&names)
    }

    /// The JSON the spec builds from an actor: `properties` left out
    /// where the `act` names no `iss`.
    fn json_of(actor: &proto::Actor) -> Value {
        let mut entity = json!({"type": actor.r#type, "id": actor.id});
        if !actor.iss.is_empty() {
            entity["properties"] = json!({"iss": actor.iss});
        }
        json!({"context": {"actor": entity}})
    }

    #[test]
    fn the_specs_example_round_trips_through_the_contracts_actor() {
        let without_iss = r#"{"context": {"actor": {"type": "bot", "id": "<act.sub>"}}}"#;
        for example in [SPEC_EXAMPLE, without_iss] {
            let request = proto_of(example).unwrap();

            let actor = request.actor.expect("the actor is read");
            assert_eq!(
                json_of(&actor),
                serde_json::from_str::<Value>(example).unwrap()
            );
        }
        let actor = proto_of(SPEC_EXAMPLE).unwrap().actor.unwrap();
        assert_eq!(
            actor,
            proto::Actor {
                r#type: "bot".into(),
                id: "<act.sub>".into(),
                iss: "<act.iss>".into(),
            }
        );
    }

    #[test]
    fn the_actor_is_taken_out_of_the_context_and_the_rest_stays() {
        let request = proto_of(
            r#"{"context": {"path": "src", "actor": {"type": "bot", "id": "grn:acme/iam/bot/b"}}}"#,
        )
        .unwrap();

        let context = request.context.expect("the context stays");
        let keys: Vec<&String> = context.fields.keys().collect();
        assert_eq!(keys, ["path"]);
        assert!(request.actor.is_some());
        // The control: a context with no actor names none.
        let plain = proto_of(r#"{"context": {"path": "src"}}"#).unwrap();
        assert_eq!(plain.actor, None);
        assert_eq!(plain.context, Some(context));
    }

    #[test]
    fn an_actor_holding_more_than_the_spec_names_is_refused() {
        for body in [
            r#"{"context": {"actor": {"type": "bot", "id": "b", "name": "x"}}}"#,
            r#"{"context": {"actor": {"type": "bot", "id": "b", "properties": {"iss": "i", "sub": "s"}}}}"#,
            r#"{"context": {"actor": "grn:acme/iam/bot/b"}}"#,
        ] {
            assert!(
                matches!(proto_of(body), Err(ServiceError::Malformed(_))),
                "{body}"
            );
        }
        // The control: the spec's own form.
        assert!(proto_of(SPEC_EXAMPLE).is_ok());
    }

    /// The schema would refuse an `actor` an action's property carried
    /// into the context too; this refuses it as the binding's own rule,
    /// whatever the schema later declares.
    #[test]
    fn an_outside_services_action_property_named_actor_is_refused() {
        let manifests = Manifests::load().unwrap();
        let registration: Registration = serde_json::from_str(
            r#"{"sub": "mvmd-node", "service": "sandbox", "org": "acme", "namespaces": ["acme-ns"]}"#,
        )
        .unwrap();
        let names = Names {
            manifests: &manifests,
            outside: Some(&registration),
        };
        let ask = |properties: &str| {
            let body = format!(
                r#"{{"action": {{"name": "sandbox.file.read", "properties": {properties}}}}}"#
            );
            read::<Evaluation>(body.as_bytes())?.into_proto(&names)
        };

        let refused = ask(r#"{"actor": {"type": "bot", "id": "grn:acme/iam/bot/b"}}"#);
        assert!(
            matches!(refused, Err(ServiceError::Grounds(_))),
            "{refused:?}"
        );
        // The control: another property is carried into the context.
        let path = ask(r#"{"path": "/etc"}"#).unwrap();
        let keys: Vec<String> = path.context.unwrap().fields.into_keys().collect();
        assert_eq!(keys, ["path"]);
        assert_eq!(path.actor, None);
    }

    #[test]
    fn a_batch_reads_the_actor_of_its_defaults_and_of_each_entry() {
        let manifests = Manifests::load().unwrap();
        let names = Names {
            manifests: &manifests,
            outside: None,
        };
        let body = r#"{
            "context": {"actor": {"type": "bot", "id": "grn:acme/iam/bot/a"}},
            "evaluations": [
                {"context": {"actor": {"type": "bot", "id": "grn:acme/iam/bot/b"}}},
                {}
            ]
        }"#;

        let request = read::<Evaluations>(body.as_bytes())
            .unwrap()
            .into_proto(&names)
            .unwrap();

        let id = |actor: &Option<proto::Actor>| actor.as_ref().map(|actor| actor.id.clone());
        assert_eq!(id(&request.actor), Some("grn:acme/iam/bot/a".into()));
        assert_eq!(
            request
                .evaluations
                .iter()
                .map(|entry| id(&entry.actor))
                .collect::<Vec<_>>(),
            [Some("grn:acme/iam/bot/b".into()), None]
        );
    }
}
