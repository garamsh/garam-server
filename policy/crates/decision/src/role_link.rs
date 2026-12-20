use std::collections::HashMap;

use cedar_policy::{EntityUid, PolicyId, SlotId};

use crate::error::Error;

/// A role a template grants.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Role {
    /// `role-owner`.
    Owner,
    /// `role-admin`.
    Admin,
    /// `role-member`.
    Member,
    /// `role-worker`, the work a bot does in its organization, held in
    /// the organization's scope alone (ADR-0351).
    Worker,
}

/// Which template set a role links through.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RoleScope {
    /// An organization and all it contains.
    Organization,
    /// One team or project and nothing inside it.
    TeamOrProject,
    /// One bot and nothing else, which only the owner role is linked
    /// on: `role-bot-owner` (ADR-0351).
    Bot,
}

/// A role assignment: one template linked to one subject and one
/// resource, which makes one readable policy.
#[derive(Debug, Clone)]
pub struct RoleLink {
    /// The linked policy's id.
    pub id: PolicyId,
    /// The role granted.
    pub role: Role,
    /// The template set.
    pub scope: RoleScope,
    /// Who holds it: a user, a bot, or a team or project whose
    /// members hold it.
    pub principal: EntityUid,
    /// What it is held on.
    pub resource: EntityUid,
}

impl RoleLink {
    /// The template the link is drawn from, and none for a role its
    /// scope has no template of, which [`Self::check_scope`] refuses.
    fn template_id(&self) -> Option<PolicyId> {
        let id = match (self.scope, self.role) {
            (RoleScope::Organization, Role::Owner) => "role-org-owner",
            (RoleScope::Organization, Role::Admin) => "role-org-admin",
            (RoleScope::Organization, Role::Member) => "role-org-member",
            (RoleScope::Organization, Role::Worker) => "role-org-worker",
            (RoleScope::TeamOrProject, Role::Owner) => "role-scoped-owner",
            (RoleScope::TeamOrProject, Role::Admin) => "role-scoped-admin",
            (RoleScope::TeamOrProject, Role::Member) => "role-scoped-member",
            (RoleScope::Bot, Role::Owner) => "role-bot-owner",
            (RoleScope::TeamOrProject, Role::Worker)
            | (RoleScope::Bot, Role::Admin | Role::Member | Role::Worker) => return None,
        };
        Some(PolicyId::new(id))
    }

    pub(crate) fn slots(&self) -> HashMap<SlotId, EntityUid> {
        HashMap::from([
            (SlotId::principal(), self.principal.clone()),
            (SlotId::resource(), self.resource.clone()),
        ])
    }

    /// Refuses a link its templates would misread: an organization
    /// template on a team would reach the team's member bots, and an
    /// organization as principal would grant through containment what
    /// only `OrgMembers` may state (ADR-0137). A role its scope has no
    /// template of is refused too: the worker role is an
    /// organization's, and a bot's scope holds the owner role alone
    /// (ADR-0351). A link that fits answers the template it is drawn
    /// from.
    pub(crate) fn check_scope(&self) -> Result<PolicyId, Error> {
        let principal = self.principal.type_name().to_string();
        if !matches!(
            principal.as_str(),
            "Iam::User" | "Iam::Bot" | "Iam::Team" | "Iam::Project"
        ) {
            return Err(Error::RoleLinkPrincipal {
                link: self.id.to_string(),
                principal,
            });
        }
        let resource = self.resource.type_name().to_string();
        let (scope, fits) = match self.scope {
            RoleScope::Organization => ("organization", resource == "Iam::Org"),
            RoleScope::TeamOrProject => (
                "team or project",
                resource == "Iam::Team" || resource == "Iam::Project",
            ),
            RoleScope::Bot => ("bot", resource == "Iam::Bot"),
        };
        if fits {
            return self.template_id().ok_or_else(|| Error::RoleLinkRole {
                link: self.id.to_string(),
                scope,
            });
        }
        Err(Error::RoleLinkScope {
            link: self.id.to_string(),
            scope,
            resource,
        })
    }
}
