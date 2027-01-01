//! Whether a guardrail may be on somebody, which loosening it asks of
//! those who loosen it (ADR-0473 decision 5).

use cedar_policy::{
    Authorizer, Entities, EntityUid, Policy, PolicySet, PrincipalConstraint, RequestBuilder,
};
use serde_json::Value;

use crate::error::Error;
use crate::policy_source::OrgGrn;

/// The types that name everybody of an organization.
const ALL_OF: [&str; 2] = ["Iam::Org", "Iam::OrgMembers"];

/// The type of a person.
const PERSON: &str = "Iam::User";

/// How a guardrail may be on a principal, whatever the action, the
/// resource and the context: what is left of it to be settled by them.
/// Two of these that are equal are on the principal alike.
#[derive(Debug, PartialEq, Eq)]
pub struct Hold {
    /// It matches whatever they are.
    satisfied: bool,
    /// Its evaluation failed already, which denies as a match does
    /// ([`Decision::from_response`](crate::decision::Decision)).
    errs: bool,
    /// The conditions still to be settled.
    left: Vec<Value>,
}

/// How `guardrail` may be on `principal`, and `None` where it is certain
/// not to match. `entities` holds the principal and everything it
/// reaches.
pub fn hold(
    guardrail: &Policy,
    principal: &EntityUid,
    entities: &Entities,
) -> Result<Option<Hold>, Error> {
    let policies = PolicySet::from_policies([guardrail.clone()])
        .map_err(|error| Error::Evaluation(error.into()))?;
    let request = RequestBuilder::default()
        .principal(principal.clone())
        .build();
    let response =
        Authorizer::new().is_authorized_partial(&request, &policies, &entities.clone().partial());
    let satisfied = response.definitely_satisfied().next().is_some();
    let errs = response.definitely_errored().next().is_some();
    let mut left = Vec::new();
    for residual in response.nontrivial_residuals() {
        let mut tree = residual
            .to_json()
            .map_err(|error| Error::Evaluation(error.into()))?;
        if !never_holds(&tree["conditions"]) {
            left.push(tree["conditions"].take());
        }
    }
    Ok((satisfied || errs || !left.is_empty()).then_some(Hold {
        satisfied,
        errs,
        left,
    }))
}

/// Whether some condition of a residual is certain not to hold. Cedar
/// leaves `unknown && false` as it is, since the unknown side may fail.
/// It is counted as not holding: a policy that passed strict validation
/// fails by arithmetic overflow alone, and one that does denies the
/// question the write asks first.
fn never_holds(conditions: &Value) -> bool {
    conditions
        .as_array()
        .into_iter()
        .flatten()
        .any(|condition| {
            let unless = condition["kind"] == "unless";
            certain(&condition["body"]) == Some(unless)
        })
}

/// What the expression tree comes to wherever it comes to anything,
/// where that is one value whatever is not known.
fn certain(tree: &Value) -> Option<bool> {
    let fields = tree.as_object()?;
    if let Some(value) = fields.get("Value") {
        return value.as_bool();
    }
    if let Some(of) = fields.get("!") {
        return certain(&of["arg"]).map(|value| !value);
    }
    if let Some(of) = fields.get("if-then-else") {
        let (then, other) = (certain(&of["then"]), certain(&of["else"]));
        return match certain(&of["if"]) {
            Some(true) => then,
            Some(false) => other,
            None => then.filter(|_| then == other),
        };
    }
    // `&&` is settled by a false side and `||` by a true one.
    let (of, settles) = match (fields.get("&&"), fields.get("||")) {
        (Some(of), _) => (of, false),
        (_, Some(of)) => (of, true),
        _ => return None,
    };
    match (certain(&of["left"]), certain(&of["right"])) {
        (Some(left), _) if left == settles => Some(settles),
        (_, Some(right)) if right == settles => Some(settles),
        (Some(_), Some(_)) => Some(!settles),
        _ => None,
    }
}

/// Whether `guardrail` is on everybody: its principal is open, or is all
/// people, or all of `org`, and no condition of it reads the principal.
pub fn on_everybody(guardrail: &Policy, org: &OrgGrn) -> Result<bool, Error> {
    let all = |entity: &EntityUid| {
        ALL_OF.contains(&entity.type_name().to_string().as_str())
            && entity.id().unescaped() == org.as_str()
    };
    let head = match guardrail.principal_constraint() {
        PrincipalConstraint::Any => true,
        PrincipalConstraint::In(entity) => all(&entity),
        PrincipalConstraint::Is(of) => of.to_string() == PERSON,
        PrincipalConstraint::IsIn(of, entity) => of.to_string() == PERSON && all(&entity),
        PrincipalConstraint::Eq(_) => false,
    };
    let tree = guardrail
        .to_json()
        .map_err(|error| Error::Evaluation(error.into()))?;
    Ok(head && !reads_principal(&tree["conditions"]))
}

/// Whether what `policy` says of a principal may turn on being `of` or a
/// member of it: its head names it, or a condition reads the principal.
///
/// # Errors
///
/// [`Error::Evaluation`] where the policy cannot be read as a tree.
pub fn names_principal(policy: &Policy, of: &EntityUid) -> Result<bool, Error> {
    let head = match policy.principal_constraint() {
        PrincipalConstraint::In(entity)
        | PrincipalConstraint::Eq(entity)
        | PrincipalConstraint::IsIn(_, entity) => &entity == of,
        PrincipalConstraint::Any | PrincipalConstraint::Is(_) => false,
    };
    let tree = policy
        .to_json()
        .map_err(|error| Error::Evaluation(error.into()))?;
    Ok(head || reads_principal(&tree["conditions"]))
}

/// Whether the expression tree names the request's principal.
fn reads_principal(tree: &Value) -> bool {
    match tree {
        Value::Object(fields) => {
            fields.get("Var").and_then(Value::as_str) == Some("principal")
                || fields.values().any(reads_principal)
        }
        Value::Array(items) => items.iter().any(reads_principal),
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use cedar_policy::{Entity, PolicyId};

    use super::*;

    const ADA: &str = r#"Iam::User::"grn:acme/iam/user/ada""#;

    fn forbid(head: &str, body: &str) -> Policy {
        let source = format!("forbid ({head}, action, resource) {body};");
        Policy::parse(Some(PolicyId::new("guardrail")), source).unwrap()
    }

    #[test]
    fn one_is_certain_to_leave_a_principal_alone_or_is_on_it() {
        let ada: EntityUid = ADA.parse().unwrap();
        let team: EntityUid = r#"Iam::Team::"crew""#.parse().unwrap();
        let entities = Entities::from_entities(
            [
                Entity::new_no_attrs(ada.clone(), [team.clone()].into()),
                Entity::new_no_attrs(team, [].into()),
            ],
            None,
        )
        .unwrap();
        let on = |head, body| {
            hold(&forbid(head, body), &ada, &entities)
                .unwrap()
                .is_some()
        };

        assert!(on("principal", ""));
        assert!(on(r#"principal in Iam::Team::"crew""#, ""));
        assert!(!on(r#"principal in Iam::Team::"others""#, ""));
        assert!(!on(
            r#"principal == Iam::User::"grn:acme/iam/user/kim""#,
            ""
        ));
        assert!(!on("principal is Iam::Bot", ""));
        // A condition on what is not known may hold.
        assert!(on("principal", "when { context.late }"));
        assert!(on(
            "principal",
            r#"when { action == Iam::Action::"org.read" }"#
        ));
        assert!(!on(
            "principal",
            r#"unless { principal in Iam::Team::"crew" }"#
        ));
        // The same where the head says which action, which is not known.
        let read = r#"principal is Iam::User, action == Iam::Action::"org.read""#;
        let on_reading = |body: &str| {
            let source = format!("forbid ({read}, resource) {body};");
            let policy = Policy::parse(Some(PolicyId::new("guardrail")), source).unwrap();
            hold(&policy, &ada, &entities).unwrap().is_some()
        };
        assert!(on_reading(""));
        assert!(on_reading(r#"unless { principal in Iam::Team::"others" }"#));
        for left_out in [
            r#"unless { principal in Iam::Team::"crew" }"#,
            r#"when { !(principal in Iam::Team::"crew") }"#,
            r#"when { context.late && principal in Iam::Team::"others" }"#,
            r#"unless { context.late || principal in Iam::Team::"crew" }"#,
            r#"when { if context.late then false else principal in Iam::Team::"others" }"#,
            r#"when { if principal in Iam::Team::"crew" then false else context.late }"#,
        ] {
            assert!(!on_reading(left_out), "{left_out}");
        }
        for may in [
            r#"when { context.late && principal in Iam::Team::"crew" }"#,
            r#"when { context.late || principal in Iam::Team::"others" }"#,
            r#"unless { context.late && principal in Iam::Team::"crew" }"#,
            r#"when { if context.late then true else principal in Iam::Team::"others" }"#,
        ] {
            assert!(on_reading(may), "{may}");
        }
    }

    #[test]
    fn one_whose_evaluation_fails_is_on_the_principal() {
        let ada: EntityUid = ADA.parse().unwrap();
        let entities =
            Entities::from_entities([Entity::new_no_attrs(ada.clone(), [].into())], None).unwrap();
        let overflows = forbid("principal", "when { 9223372036854775807 + 1 > 0 }");

        assert!(hold(&overflows, &ada, &entities).unwrap().is_some());
    }

    #[test]
    fn one_on_everybody_names_nobody_out() {
        let org = OrgGrn::new("grn:root/iam/org/acme");
        let everybody = |head, body| on_everybody(&forbid(head, body), &org).unwrap();

        assert!(everybody("principal", ""));
        assert!(everybody("principal is Iam::User", ""));
        assert!(everybody(
            r#"principal in Iam::OrgMembers::"grn:root/iam/org/acme""#,
            ""
        ));
        assert!(everybody("principal", "when { context.late }"));
        assert!(!everybody("principal is Iam::Bot", ""));
        assert!(!everybody(r#"principal in Iam::Team::"crew""#, ""));
        assert!(!everybody(
            "principal",
            r#"unless { principal in Iam::Team::"crew" }"#
        ));
    }
}
