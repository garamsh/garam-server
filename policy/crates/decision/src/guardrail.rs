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

/// Whether `guardrail` is not certain not to match `principal`, whatever
/// the action, the resource and the context. `entities` holds the
/// principal and everything it reaches.
pub fn may_be_on(
    guardrail: &Policy,
    principal: &EntityUid,
    entities: &Entities,
) -> Result<bool, Error> {
    let policies = PolicySet::from_policies([guardrail.clone()])
        .map_err(|error| Error::Evaluation(error.into()))?;
    let request = RequestBuilder::default()
        .principal(principal.clone())
        .build();
    let response =
        Authorizer::new().is_authorized_partial(&request, &policies, &entities.clone().partial());
    Ok(response.definitely_satisfied().next().is_some()
        || response.nontrivial_residuals().next().is_some())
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
        let on = |head, body| may_be_on(&forbid(head, body), &ada, &entities).unwrap();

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
