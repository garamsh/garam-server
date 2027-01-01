//! The actions ADR-0473 decision 18 divided, and what each operation
//! that asks a part asked before. A policy version stored before the
//! division is asked by that earlier action, so it answers as it did.

/// What an operation that now asks `action` of a `resource_type` asked
/// before, where the action is a part. An operation that asked
/// something else names it itself ([`crate::Engine::asked_before`]).
pub(crate) fn before(action: &str, resource_type: &str) -> Option<&'static str> {
    Some(match action {
        // A team's roles were written with the team, and a project's
        // are given on the organization as it is made.
        "iam:group.grant" if resource_type == "Iam::Team" => "iam:group.update",
        "iam:project.grant" if resource_type == "Iam::Org" => "iam:project.create",
        "iam:org.edit"
        | "iam:connection.manage"
        | "iam:trust-policy.manage"
        | "iam:plugin.manage" => "iam:org.update",
        "iam:org.invitation-manage"
        | "iam:org.member-role"
        | "iam:org.member-suspend"
        | "iam:org.member-remove" => "iam:org.invite",
        "iam:policy.link" | "iam:group.grant" => "iam:policy.attach",
        "iam:project.grant" => "iam:project.update",
        _ => return None,
    })
}

/// Whether an operation that asks `part` may have asked `action`
/// before: one that writes an entity's roles asked for the write alone.
pub(crate) fn asked_beside(part: &str, action: &str) -> bool {
    matches!(
        (part, action),
        ("iam:group.grant", "iam:group.create" | "iam:group.update")
            | (
                "iam:project.grant",
                "iam:project.create" | "iam:project.update"
            )
    )
}
