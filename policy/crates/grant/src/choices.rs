//! A permit or a guardrail as choices: who, what, where and when. There
//! is one written form of choices, and a text is read as choices only
//! where writing them again gives the same syntax tree (ADR-0427).

use std::collections::HashMap;
use std::sync::{Mutex, MutexGuard, PoisonError};

use cedar_policy::{EntityId, EntityTypeName, EntityUid, Policy, PolicyId, ResourceConstraint};
use decision::{Engine, OrgGrn};
use serde_json::Value;

use crate::body::{BodyKind, Content};

/// An entity as its type name and its id.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Named {
    /// The entity's type, qualified: `Iam::User`.
    pub r#type: String,
    /// The entity's GRN.
    pub id: String,
}

/// One item of who or of where.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Target {
    /// One entity.
    One(Named),
    /// All in one entity.
    Within(Named),
    /// All of a kind.
    Kind(String),
    /// All of a kind in one entity.
    KindWithin(String, Named),
}

/// One thing a request's context must hold.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Condition {
    /// The context's key.
    pub key: String,
    /// What it equals.
    pub value: String,
}

/// What a policy says, as choices. Within who, the actions and where any
/// item suffices, every entry of when must hold, and the four lists all
/// hold. An empty list leaves its part open.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Choices {
    /// Who.
    pub who: Vec<Target>,
    /// The actions, by their names on the wire: `iam:org.read`.
    pub actions: Vec<String>,
    /// On what.
    pub r#where: Vec<Target>,
    /// What the request's context holds, each entry of it.
    pub when: Vec<Condition>,
}

/// Writes choices as the text of one policy. `Err` says which choice has
/// no written form.
pub(crate) fn write(
    engine: &Engine,
    org: &OrgGrn,
    kind: BodyKind,
    choices: &Choices,
) -> Result<String, String> {
    let permit = kind == BodyKind::Permit;
    let effect = if permit { "permit" } else { "forbid" };
    let mut conditions = Vec::new();

    let principal = scope("principal", &choices.who, &mut conditions)?
        .unwrap_or_else(|| "principal".to_owned());
    let actions = choices
        .actions
        .iter()
        .map(|name| match engine.manifests().action(name) {
            Ok(action) => Ok(action.to_string()),
            Err(_) => Err(format!("{name:?} is not an action")),
        })
        .collect::<Result<Vec<_>, _>>()?;
    let action = match actions.as_slice() {
        [] => "action".to_owned(),
        [one] => format!("action == {one}"),
        many => format!("action in [{}]", many.join(", ")),
    };
    let mut resource = scope("resource", &choices.r#where, &mut conditions)?;
    // A permit's scope names the organization even where the choice of
    // several is written in a condition (ADR-0427 item 3).
    if permit && choices.r#where.len() > 1 {
        let org = literal(&Named {
            r#type: "Iam::Org".to_owned(),
            id: org.as_str().to_owned(),
        })?;
        resource = Some(format!("resource in {org}"));
    }
    let resource = resource.unwrap_or_else(|| "resource".to_owned());

    for condition in &choices.when {
        let Condition { key, value } = condition;
        if !is_identifier(key) {
            return Err(format!("{key:?} is not a context key"));
        }
        conditions.push(format!("context.{key} == \"{}\"", escaped(value)));
    }

    let mut text = format!("{effect} ({principal}, {action}, {resource})");
    for condition in conditions {
        text.push_str(&format!(" when {{ {condition} }}"));
    }
    text.push(';');
    Ok(text)
}

/// The scope of a list of one item. A longer list goes to `conditions`
/// as alternatives, and leaves the scope open.
fn scope(
    variable: &str,
    targets: &[Target],
    conditions: &mut Vec<String>,
) -> Result<Option<String>, String> {
    let written = targets
        .iter()
        .map(|target| item(variable, target))
        .collect::<Result<Vec<_>, _>>()?;
    Ok(match written.as_slice() {
        [] => None,
        [one] => Some(one.clone()),
        many => {
            conditions.push(many.join(" || "));
            None
        }
    })
}

fn item(variable: &str, target: &Target) -> Result<String, String> {
    Ok(match target {
        Target::One(entity) => format!("{variable} == {}", literal(entity)?),
        Target::Within(entity) => format!("{variable} in {}", literal(entity)?),
        Target::Kind(kind) => format!("{variable} is {}", type_name(kind)?),
        Target::KindWithin(kind, entity) => {
            format!("{variable} is {} in {}", type_name(kind)?, literal(entity)?)
        }
    })
}

fn type_name(name: &str) -> Result<EntityTypeName, String> {
    name.parse()
        .map_err(|_| format!("{name:?} is not an entity type"))
}

fn literal(entity: &Named) -> Result<String, String> {
    Ok(
        EntityUid::from_type_name_and_id(type_name(&entity.r#type)?, EntityId::new(&entity.id))
            .to_string(),
    )
}

/// A string as a Cedar literal holds it, without its quotes.
fn escaped(value: &str) -> String {
    AsRef::<str>::as_ref(&EntityId::new(value).escaped()).to_owned()
}

fn is_identifier(text: &str) -> bool {
    text.starts_with(|first: char| first.is_ascii_alphabetic() || first == '_')
        && text.chars().all(|c| c.is_ascii_alphanumeric() || c == '_')
}

/// The choices `source`, which parsed to `policy`, says exactly, and
/// none where it says anything they do not hold: writing them gives
/// another tree, or the text has a comment or an annotation.
pub(crate) fn read(
    engine: &Engine,
    org: &OrgGrn,
    kind: BodyKind,
    source: &str,
    policy: &Policy,
) -> Option<Choices> {
    if has_comment(source) || policy.annotations().next().is_some() {
        return None;
    }
    std::thread::scope(|threads| {
        std::thread::Builder::new()
            .stack_size(TREE_STACK)
            .spawn_scoped(threads, || compared(engine, org, kind, policy))
            .ok()?
            .join()
            .ok()?
    })
}

/// What a stored permit or guardrail says.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Reading {
    /// The one resource the head names, by `resource ==` or `resource
    /// in`, where it is a GRN and not the whole organization.
    pub resource: Option<String>,
    /// The text as choices, where writing them gives it (ADR-0427).
    pub choices: Option<Choices>,
}

/// The readings of stored texts, kept: a list reads every rule of an
/// organization, and reading one costs far more than looking it up. A
/// reading is kept under the text itself, so a version written again,
/// or a policy deleted and created again, is never answered with another
/// text's reading.
#[derive(Debug, Default)]
pub struct Readings {
    held: Mutex<Held>,
}

#[derive(Debug, Default)]
struct Held {
    by_text: HashMap<(String, bool, String), Reading>,
    bytes: usize,
}

/// The most bytes of text the readings are kept for. Past it all are
/// dropped and read again.
const HELD_TEXT: usize = 16 * 1024 * 1024;

impl Readings {
    /// What a stored version says. A role link says neither.
    #[must_use]
    pub fn of(&self, engine: &Engine, org: &OrgGrn, content: &Content) -> Reading {
        let (kind, source) = match content {
            Content::RoleLink { .. } => return Reading::default(),
            Content::Guardrail(source) => (BodyKind::Guardrail, source),
            Content::Permit(source) => (BodyKind::Permit, source),
        };
        let key = (
            org.as_str().to_owned(),
            kind == BodyKind::Permit,
            source.clone(),
        );
        if let Some(found) = self.held().by_text.get(&key) {
            return found.clone();
        }
        // Read with the lock open: two readers of one new text read it
        // twice and keep one.
        let reading = reading(engine, org, kind, source);
        let mut held = self.held();
        if held.bytes + source.len() > HELD_TEXT {
            *held = Held::default();
        }
        if held.by_text.insert(key, reading.clone()).is_none() {
            held.bytes += source.len();
        }
        reading
    }

    /// The map, also after a holder panicked: nothing is kept half
    /// written.
    fn held(&self) -> MutexGuard<'_, Held> {
        self.held.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

/// One action a permit gives on one entity.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Gift {
    pub action: String,
    pub on: Named,
    /// Whether it is given on everything inside the entity too.
    pub within: bool,
}

/// What a permit of these `choices` gives: each action on each entity it
/// names. `None` where that cannot be told, which is a permit that asks
/// the request's context, or whose actions or resources are open or a
/// kind.
#[must_use]
pub fn gives(engine: &Engine, choices: &Choices) -> Option<Vec<Gift>> {
    if !choices.when.is_empty() || choices.actions.is_empty() || choices.r#where.is_empty() {
        return None;
    }
    let mut given = Vec::new();
    for target in &choices.r#where {
        let (on, within) = match target {
            Target::One(on) => (on, false),
            Target::Within(on) => (on, holds(engine, &on.r#type)),
            _ => return None,
        };
        for action in &choices.actions {
            given.push(Gift {
                action: action.clone(),
                on: on.clone(),
                within,
            });
        }
    }
    Some(given)
}

/// Whether the schema lets an entity of some type stand in one of `kind`.
fn holds(engine: &Engine, kind: &str) -> bool {
    let Ok(kind) = kind.parse::<EntityTypeName>() else {
        return false;
    };
    let schema = engine.schema();
    schema.entity_types().any(|member| {
        schema
            .ancestors(member)
            .is_some_and(|mut holders| holders.any(|holder| *holder == kind))
    })
}

fn reading(engine: &Engine, org: &OrgGrn, kind: BodyKind, source: &str) -> Reading {
    let Ok(policy) = Policy::parse(Some(PolicyId::new("stored")), source) else {
        return Reading::default();
    };
    Reading {
        resource: named_resource(org, &policy),
        choices: read(engine, org, kind, source, &policy),
    }
}

/// The GRN of the one resource `policy`'s head names.
fn named_resource(org: &OrgGrn, policy: &Policy) -> Option<String> {
    let entity = match policy.resource_constraint() {
        ResourceConstraint::Eq(entity) | ResourceConstraint::In(entity) => entity,
        ResourceConstraint::Any | ResourceConstraint::Is(_) | ResourceConstraint::IsIn(..) => {
            return None;
        }
    };
    let id = entity.id().unescaped();
    (id.starts_with("grn:") && id != org.as_str()).then(|| id.to_owned())
}

/// The stack a syntax tree is read on. Cedar recurses over the tree of a
/// `+` or `.` chain as it gives it out, and the longest a write takes
/// overflows 1 MiB, half of what a request runs on.
pub(crate) const TREE_STACK: usize = 16 * 1024 * 1024;

/// The choices `policy`'s tree suggests, where writing them gives it.
fn compared(engine: &Engine, org: &OrgGrn, kind: BodyKind, policy: &Policy) -> Option<Choices> {
    let mut tree = policy.to_json().ok()?;
    let choices = suggest(engine, org, kind, &tree)?;
    let written = write(engine, org, kind, &choices).ok()?;
    let written = Policy::parse(Some(PolicyId::new("written")), written).ok()?;
    let mut written = written.to_json().ok()?;
    one_action_as_equals(&mut tree);
    one_action_as_equals(&mut written);
    (tree == written).then_some(choices)
}

/// `action in [A]` and `action == A` are one thing where `A` is an
/// action and no group, which is all [`suggest`] reads.
fn one_action_as_equals(tree: &mut Value) {
    let Some(scope) = tree.get_mut("action").and_then(Value::as_object_mut) else {
        return;
    };
    let only = match scope.get("entities").and_then(Value::as_array) {
        Some(entities) if entities.len() == 1 => entities.first().cloned(),
        _ => scope.get("entity").cloned(),
    };
    let Some(only) = only else {
        return;
    };
    scope.clear();
    scope.insert("op".to_owned(), Value::from("=="));
    scope.insert("entity".to_owned(), only);
}

/// The choices a tree suggests. It may overlook part of a tree: the
/// comparison in [`read`] is what refuses that.
fn suggest(engine: &Engine, org: &OrgGrn, kind: BodyKind, tree: &Value) -> Option<Choices> {
    let mut choices = Choices {
        who: scope_of(tree.get("principal")?)?,
        actions: actions_of(engine, tree.get("action")?)?,
        r#where: scope_of(tree.get("resource")?)?,
        when: Vec::new(),
    };
    let mut alternatives_of_resource = false;
    for condition in tree.get("conditions")?.as_array()? {
        if condition.get("kind")?.as_str()? != "when" {
            return None;
        }
        let body = condition.get("body")?;
        if let Some(found) = context_of(body) {
            choices.when.push(found);
            continue;
        }
        let (variable, targets) = alternatives(body)?;
        match variable {
            "principal" if choices.who.is_empty() => choices.who = targets,
            "resource" if !alternatives_of_resource => {
                let organization = Target::Within(Named {
                    r#type: "Iam::Org".to_owned(),
                    id: org.as_str().to_owned(),
                });
                let scoped = kind == BodyKind::Permit && choices.r#where == [organization];
                if !scoped && !choices.r#where.is_empty() {
                    return None;
                }
                choices.r#where = targets;
                alternatives_of_resource = true;
            }
            _ => return None,
        }
    }
    Some(choices)
}

fn named(value: &Value) -> Option<Named> {
    Some(Named {
        r#type: value.get("type")?.as_str()?.to_owned(),
        id: value.get("id")?.as_str()?.to_owned(),
    })
}

fn scope_of(scope: &Value) -> Option<Vec<Target>> {
    let target = match scope.get("op")?.as_str()? {
        "All" => return Some(Vec::new()),
        "==" => Target::One(named(scope.get("entity")?)?),
        "in" => Target::Within(named(scope.get("entity")?)?),
        "is" => {
            let kind = scope.get("entity_type")?.as_str()?.to_owned();
            match scope.get("in") {
                Some(within) => Target::KindWithin(kind, named(within.get("entity")?)?),
                None => Target::Kind(kind),
            }
        }
        _ => return None,
    };
    Some(vec![target])
}

/// The names of the scope's actions. A group is none of them.
fn actions_of(engine: &Engine, scope: &Value) -> Option<Vec<String>> {
    let entities: Vec<&Value> = match scope.get("op")?.as_str()? {
        "All" => return Some(Vec::new()),
        "==" => vec![scope.get("entity")?],
        "in" => match scope.get("entities") {
            Some(entities) => entities.as_array()?.iter().collect(),
            None => vec![scope.get("entity")?],
        },
        _ => return None,
    };
    entities
        .into_iter()
        .map(|entity| action_name(engine, &named(entity)?))
        .collect()
}

fn action_name(engine: &Engine, action: &Named) -> Option<String> {
    engine
        .manifests()
        .services()
        .iter()
        .filter(|service| action.r#type == format!("{}::Action", service.namespace))
        .flat_map(|service| &service.actions)
        .find(|found| found.id == action.id && found.applies_to.is_some())
        .map(|found| found.name.clone())
}

/// `context.<key> == "<value>"`.
fn context_of(body: &Value) -> Option<Condition> {
    let equals = body.get("==")?;
    let attribute = equals.get("left")?.get(".")?;
    if attribute.get("left")?.get("Var")?.as_str()? != "context" {
        return None;
    }
    Some(Condition {
        key: attribute.get("attr")?.as_str()?.to_owned(),
        value: equals.get("right")?.get("Value")?.as_str()?.to_owned(),
    })
}

/// A chain of `||` whose every side is one item of one variable.
fn alternatives(body: &Value) -> Option<(&str, Vec<Target>)> {
    if let Some(or) = body.get("||") {
        let (variable, mut targets) = alternatives(or.get("left")?)?;
        let (other, more) = alternatives(or.get("right")?)?;
        targets.extend(more);
        return (variable == other).then_some((variable, targets));
    }
    let (operator, operands) = body.as_object()?.iter().next()?;
    let variable = operands.get("left")?.get("Var")?.as_str()?;
    let entity = |value: &Value| named(value.get("Value")?.get("__entity")?);
    let target = match operator.as_str() {
        "==" => Target::One(entity(operands.get("right")?)?),
        "in" => Target::Within(entity(operands.get("right")?)?),
        "is" => {
            let kind = operands.get("entity_type")?.as_str()?.to_owned();
            match operands.get("in") {
                Some(within) => Target::KindWithin(kind, entity(within)?),
                None => Target::Kind(kind),
            }
        }
        _ => return None,
    };
    Some((variable, vec![target]))
}

/// Whether the text holds a comment, which a syntax tree does not.
fn has_comment(source: &str) -> bool {
    let (mut quoted, mut escaped, mut slash) = (false, false, false);
    for c in source.chars() {
        if quoted {
            match c {
                _ if escaped => escaped = false,
                '\\' => escaped = true,
                '"' => quoted = false,
                _ => {}
            }
            continue;
        }
        if c == '/' && slash {
            return true;
        }
        slash = c == '/';
        quoted = c == '"';
    }
    false
}
