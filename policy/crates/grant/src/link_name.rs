//! The identifiers the platform writes its role links under, which
//! are reserved to it: a member's (ADR-0161), the scoped link of a
//! team or a project (ADR-0163), a bot's worker and owner links
//! (ADR-0351), and a team's grant (ADR-0363).

use decision::{OrgGrn, Role, RoleScope};
use sha2::{Digest, Sha256};

use crate::body::Content;

/// What a reserved identifier opens with: one prefix per role of an
/// organization's link, one for the scoped link of a team or a
/// project, one for a bot's owner link and one for a team's grant. The tail is not read here:
/// [`names_link`] admits the one tail each link has, so a near miss is
/// held by nobody.
pub const RESERVED_PREFIXES: [&str; 8] = [
    "link-owner-",
    "link-admin-",
    "link-member-",
    "link-worker-",
    "link-scoped-",
    "link-bot-owner-",
    "link-team-",
    DOCUMENT_PREFIX,
];

/// The prefix of an identifier that holds a document's access, a share's
/// `permit` or a narrowing `forbid`, which the platform alone writes
/// from the pages and shares it keeps (garam-server ADR-0356 decision 9).
pub const DOCUMENT_PREFIX: &str = "doc-";

/// Whether `grn` names a document's access policy of `org`.
pub fn is_document_policy(org: &OrgGrn, grn: &str) -> bool {
    org.owns_policy(grn)
        && grn
            .rsplit('/')
            .next()
            .is_some_and(|id| id.starts_with(DOCUMENT_PREFIX))
}

/// Whether `content` is what a document's access policy holds: a
/// `permit` or a `forbid`, never a role link.
pub fn names_document_policy(org: &OrgGrn, grn: &str, content: &Content) -> bool {
    is_document_policy(org, grn) && matches!(content, Content::Permit(_) | Content::Guardrail(_))
}

/// How many bytes of the member's hash the identifier keeps.
const HASH_BYTES: usize = 16;

/// The first [`HASH_BYTES`] bytes of the SHA-256 of `input`, in hex.
fn hex_of(input: &[u8]) -> String {
    Sha256::digest(input)
        .iter()
        .take(HASH_BYTES)
        .map(|byte| format!("{byte:02x}"))
        .collect()
}

fn word_of(role: Role) -> &'static str {
    match role {
        Role::Owner => "owner",
        Role::Admin => "admin",
        Role::Member => "member",
        Role::Worker => "worker",
    }
}

/// The policy that holds `role` for `member` in `org`:
/// `grn:<org>/iam/policy/link-<role>-<hex>`, with `<hex>` the first 16
/// bytes of the SHA-256 of the member's GRN. The platform names a link
/// this way, so a link written again is found again. A bot's worker
/// link is named so too, by the bot's GRN (ADR-0351).
pub fn link_policy(org: &OrgGrn, role: Role, member: &str) -> String {
    format!(
        "grn:{}/iam/policy/link-{}-{}",
        org.slug(),
        word_of(role),
        hex_of(member.as_bytes())
    )
}

/// The policy that holds `role` for `principal` on `resource`, the
/// scoped link of a team or a project in `org`:
/// `grn:<org>/iam/policy/link-scoped-<role>-<hex>`, with `<hex>` the
/// first 16 bytes of the SHA-256 of five fields in this order: the
/// role's word (`owner`, `admin` or `member`), the principal's type
/// and id, the resource's type and id. Each field is its length in
/// bytes as 8 bytes big-endian, then its bytes, so no two different
/// inputs make one byte string.
pub fn scoped_link_policy(
    org: &OrgGrn,
    role: Role,
    principal: (&str, &str),
    resource: (&str, &str),
) -> String {
    fielded_link_policy(org, "scoped", role, principal, resource)
}

/// The policy that holds `role` for the team `team` on `resource`, the
/// organization or a project of it (ADR-0363):
/// `grn:<org>/iam/policy/link-team-<role>-<hex>`, with `<hex>` computed
/// over the same five fields as [`scoped_link_policy`]'s.
pub fn team_link_policy(org: &OrgGrn, role: Role, team: &str, resource: (&str, &str)) -> String {
    fielded_link_policy(org, "team", role, ("Iam::Team", team), resource)
}

/// `grn:<org>/iam/policy/link-<kind>-<role>-<hex>`, with `<hex>` the
/// first 16 bytes of the SHA-256 of the role's word and the principal's
/// and the resource's type and id, each as its length in bytes (8
/// bytes big-endian) and then its bytes, so no two different inputs
/// make one byte string.
fn fielded_link_policy(
    org: &OrgGrn,
    kind: &str,
    role: Role,
    principal: (&str, &str),
    resource: (&str, &str),
) -> String {
    let word = word_of(role);
    let mut input = Vec::new();
    for field in [word, principal.0, principal.1, resource.0, resource.1] {
        input.extend_from_slice(&(field.len() as u64).to_be_bytes());
        input.extend_from_slice(field.as_bytes());
    }
    format!(
        "grn:{}/iam/policy/link-{kind}-{word}-{}",
        org.slug(),
        hex_of(&input)
    )
}

/// The policy that holds the owner role on `bot` in `org`:
/// `grn:<org>/iam/policy/link-bot-owner-<hex>`, with `<hex>` the first
/// 16 bytes of the SHA-256 of the bot's GRN (ADR-0351). A bot has one
/// owner, so the bot alone names the link, and the platform removes it
/// knowing only the bot.
pub fn bot_owner_link_policy(org: &OrgGrn, bot: &str) -> String {
    format!(
        "grn:{}/iam/policy/link-bot-owner-{}",
        org.slug(),
        hex_of(bot.as_bytes())
    )
}

/// Whether `grn` is an identifier of `org` that only the platform's
/// write of a link it derives may hold.
pub fn reserved(org: &OrgGrn, grn: &str) -> bool {
    org.owns_policy(grn)
        && grn.rsplit('/').next().is_some_and(|id| {
            RESERVED_PREFIXES
                .iter()
                .any(|prefix| id.starts_with(prefix))
        })
}

/// Whether `content` is the link `grn` names. A member's link is the
/// role of the identifier, held in the organization's scope by the
/// user whose hash it carries, on the organization, and a bot's worker
/// link is the worker role held so by the bot whose hash it carries. A bot's
/// owner link is the owner role held by a user on the bot of the
/// organization whose hash it carries. A scoped link is
/// the role of the identifier, held by a team or a project on itself,
/// as the platform's group and project roles are, under the
/// identifier [`scoped_link_policy`] computes from them.
pub fn names_link(org: &OrgGrn, grn: &str, content: &Content) -> bool {
    let Content::RoleLink {
        role,
        scope,
        principal: (principal_type, principal),
        resource: (resource_type, resource),
    } = content
    else {
        return false;
    };
    match scope {
        RoleScope::Organization => {
            // A person holds a member's roles and a bot the worker
            // role, which are the links the platform writes.
            let member = (principal_type == "Iam::User") == (*role != Role::Worker)
                && matches!(principal_type.as_str(), "Iam::User" | "Iam::Bot")
                && grn == link_policy(org, *role, principal);
            resource_type == "Iam::Org"
                && resource == org.as_str()
                && (member
                    || names_team_grant(
                        org,
                        grn,
                        *role,
                        (principal_type, principal),
                        (resource_type, resource),
                    ))
        }
        RoleScope::TeamOrProject => {
            let own = matches!(principal_type.as_str(), "Iam::Team" | "Iam::Project")
                && principal_type == resource_type
                && principal == resource
                && grn
                    == scoped_link_policy(
                        org,
                        *role,
                        (principal_type, principal),
                        (resource_type, resource),
                    );
            own || (resource_type == "Iam::Project"
                && org.owns_grn(resource)
                && names_team_grant(
                    org,
                    grn,
                    *role,
                    (principal_type, principal),
                    (resource_type, resource),
                ))
        }
        RoleScope::Bot => {
            *role == Role::Owner
                && principal_type == "Iam::User"
                && resource_type == "Iam::Bot"
                && org.owns_grn(resource)
                && grn == bot_owner_link_policy(org, resource)
        }
    }
}

/// Whether `grn` is the grant of a team of `org` holding `role` on
/// `resource` (ADR-0363). A team is given admin or member alone, and
/// the caller has checked the resource is the organization or a
/// project of it.
fn names_team_grant(
    org: &OrgGrn,
    grn: &str,
    role: Role,
    principal: (&str, &str),
    resource: (&str, &str),
) -> bool {
    matches!(role, Role::Admin | Role::Member)
        && principal.0 == "Iam::Team"
        && org.owns_grn(principal.1)
        && grn == team_link_policy(org, role, principal.1, resource)
}

#[cfg(test)]
mod tests {
    use super::*;

    const ACME: &str = "grn:root/iam/org/acme";
    const LEE: &str = "grn:acme/iam/user/lee";

    fn link(role: Role, scope: RoleScope, principal: (&str, &str), resource: &str) -> Content {
        Content::RoleLink {
            role,
            scope,
            principal: (principal.0.to_owned(), principal.1.to_owned()),
            resource: ("Iam::Org".to_owned(), resource.to_owned()),
        }
    }

    /// The hex is `printf 'grn:acme/iam/user/lee' | sha256sum | cut -c1-32`,
    /// the platform's `linkPolicy` over the same member.
    #[test]
    fn an_identifier_is_the_role_and_the_first_sixteen_bytes_of_the_members_hash() {
        let org = OrgGrn::new(ACME);
        assert_eq!(
            link_policy(&org, Role::Admin, LEE),
            "grn:acme/iam/policy/link-admin-fadf4f482ade12a917dd444d084659a0"
        );
        assert_ne!(
            link_policy(&org, Role::Admin, LEE),
            link_policy(&org, Role::Member, LEE)
        );
    }

    #[test]
    fn only_the_three_role_prefixes_of_an_organizations_policies_are_reserved() {
        let org = OrgGrn::new(ACME);
        for id in ["link-owner-x", "link-admin-", "link-member-a-b"] {
            assert!(reserved(&org, &format!("grn:acme/iam/policy/{id}")), "{id}");
        }
        for id in [
            "link-x",
            "link-owne",
            "linkadmin-x",
            "a-link-admin-x",
            "Link-admin-x",
        ] {
            assert!(
                !reserved(&org, &format!("grn:acme/iam/policy/{id}")),
                "{id}"
            );
        }
        assert!(!reserved(&org, "grn:globex/iam/policy/link-admin-x"));
        assert!(!reserved(&org, "grn:acme/iam/policy/link-admin-x/y"));
    }

    #[test]
    fn a_body_names_its_identifier_only_when_every_part_agrees() {
        let org = OrgGrn::new(ACME);
        let grn = link_policy(&org, Role::Member, LEE);
        let user = ("Iam::User", LEE);
        let own = link(Role::Member, RoleScope::Organization, user, ACME);
        assert!(names_link(&org, &grn, &own));

        let others = [
            link(Role::Admin, RoleScope::Organization, user, ACME),
            link(Role::Member, RoleScope::TeamOrProject, user, ACME),
            link(
                Role::Member,
                RoleScope::Organization,
                ("Iam::User", "grn:acme/iam/user/kim"),
                ACME,
            ),
            link(
                Role::Member,
                RoleScope::Organization,
                ("Iam::Bot", LEE),
                ACME,
            ),
            link(
                Role::Member,
                RoleScope::Organization,
                user,
                "grn:root/iam/org/globex",
            ),
            Content::Guardrail("forbid (principal, action, resource);".to_owned()),
            Content::Permit("permit (principal, action, resource);".to_owned()),
        ];
        for other in &others {
            assert!(!names_link(&org, &grn, other), "{other:?}");
        }
        let near = "grn:acme/iam/policy/link-member-fadf4f48";
        assert!(!names_link(&org, near, &own));
    }

    const HELPER: &str = "grn:acme/iam/bot/helper";

    /// The hex is `printf 'grn:acme/iam/bot/helper' | sha256sum | cut -c1-32`,
    /// the platform's `botPolicies` over the same bot.
    #[test]
    fn a_bots_identifiers_are_named_by_the_first_sixteen_bytes_of_its_hash() {
        let org = OrgGrn::new(ACME);
        assert_eq!(
            link_policy(&org, Role::Worker, HELPER),
            "grn:acme/iam/policy/link-worker-7e3ee8e8d36b7f391154c9cb19ca91ec"
        );
        assert_eq!(
            bot_owner_link_policy(&org, HELPER),
            "grn:acme/iam/policy/link-bot-owner-7e3ee8e8d36b7f391154c9cb19ca91ec"
        );
    }

    #[test]
    fn the_worker_and_bot_owner_prefixes_are_reserved() {
        let org = OrgGrn::new(ACME);
        for id in ["link-worker-x", "link-bot-owner-x"] {
            assert!(reserved(&org, &format!("grn:acme/iam/policy/{id}")), "{id}");
        }
        for id in ["link-workerx", "link-bot-x", "bot-owner-x"] {
            assert!(
                !reserved(&org, &format!("grn:acme/iam/policy/{id}")),
                "{id}"
            );
        }
    }

    #[test]
    fn a_body_names_a_worker_identifier_only_when_the_bot_holds_the_worker_role() {
        let org = OrgGrn::new(ACME);
        let grn = link_policy(&org, Role::Worker, HELPER);
        let bot = ("Iam::Bot", HELPER);
        assert!(names_link(
            &org,
            &grn,
            &link(Role::Worker, RoleScope::Organization, bot, ACME)
        ));
        for other in [
            link(
                Role::Worker,
                RoleScope::Organization,
                ("Iam::User", HELPER),
                ACME,
            ),
            link(Role::Member, RoleScope::Organization, bot, ACME),
        ] {
            let grn = match &other {
                Content::RoleLink { role, .. } => link_policy(&org, *role, HELPER),
                _ => unreachable!("a link"),
            };
            assert!(!names_link(&org, &grn, &other), "{other:?}");
        }
    }

    fn owned(role: Role, principal: (&str, &str), resource: (&str, &str)) -> Content {
        Content::RoleLink {
            role,
            scope: RoleScope::Bot,
            principal: (principal.0.to_owned(), principal.1.to_owned()),
            resource: (resource.0.to_owned(), resource.1.to_owned()),
        }
    }

    #[test]
    fn a_body_names_a_bot_owner_identifier_only_when_a_person_owns_that_bot() {
        let org = OrgGrn::new(ACME);
        let grn = bot_owner_link_policy(&org, HELPER);
        let bot = ("Iam::Bot", HELPER);
        let user = ("Iam::User", LEE);
        assert!(names_link(&org, &grn, &owned(Role::Owner, user, bot)));
        assert!(names_link(
            &org,
            &grn,
            &owned(Role::Owner, ("Iam::User", "grn:acme/iam/user/kim"), bot)
        ));

        for other in [
            owned(Role::Admin, user, bot),
            owned(Role::Owner, ("Iam::Bot", LEE), bot),
            owned(Role::Owner, user, ("Iam::Bot", "grn:acme/iam/bot/other")),
            owned(Role::Owner, user, ("Iam::Team", HELPER)),
        ] {
            assert!(!names_link(&org, &grn, &other), "{other:?}");
        }
        let globex = "grn:globex/iam/bot/helper";
        assert!(!names_link(
            &org,
            &bot_owner_link_policy(&org, globex),
            &owned(Role::Owner, user, ("Iam::Bot", globex))
        ));
    }

    const ENG: (&str, &str) = ("Iam::Team", "grn:acme/iam/group/eng");
    const WEB: (&str, &str) = ("Iam::Project", "grn:acme/iam/project/web");

    fn scoped(role: Role, principal: (&str, &str), resource: (&str, &str)) -> Content {
        Content::RoleLink {
            role,
            scope: RoleScope::TeamOrProject,
            principal: (principal.0.to_owned(), principal.1.to_owned()),
            resource: (resource.0.to_owned(), resource.1.to_owned()),
        }
    }

    /// The hex is the SHA-256 of the five length-prefixed fields of
    /// ADR-0163, which the platform recomputes in Go.
    #[test]
    fn a_scoped_identifier_is_fixed_to_the_hash_of_its_five_length_prefixed_fields() {
        let org = OrgGrn::new(ACME);
        assert_eq!(
            scoped_link_policy(&org, Role::Admin, ENG, ENG),
            "grn:acme/iam/policy/link-scoped-admin-057a36867e8b5d54bdfba284ee2f3a02"
        );
        assert_eq!(
            scoped_link_policy(&org, Role::Member, WEB, WEB),
            "grn:acme/iam/policy/link-scoped-member-0e9bfafcc0092e41678c97122d4c76be"
        );
    }

    #[test]
    fn two_different_roles_principals_or_resources_never_share_a_scoped_identifier() {
        let org = OrgGrn::new(ACME);
        let id = |role, principal, resource| scoped_link_policy(&org, role, principal, resource);
        let base = id(Role::Admin, ENG, ENG);
        assert_eq!(
            base,
            id(Role::Admin, ENG, ENG),
            "written again, found again"
        );
        let team = |name| ("Iam::Team", name);
        let others = [
            id(Role::Owner, ENG, ENG),
            id(Role::Admin, WEB, ENG),
            id(Role::Admin, ENG, WEB),
            id(Role::Admin, ENG, team("grn:acme/iam/group/en")),
            // The same bytes cut at another field boundary.
            id(Role::Admin, team("ab"), team("c")),
            id(Role::Admin, team("a"), team("bc")),
            id(Role::Admin, ("Iam::Teama", "b"), ("Iam::Team", "c")),
        ];
        for (at, other) in others.iter().enumerate() {
            assert_ne!(&base, other, "{at}");
            for later in &others[at + 1..] {
                assert_ne!(other, later, "{at}");
            }
        }
    }

    #[test]
    fn the_scoped_prefix_is_reserved_beside_the_three_of_a_member() {
        let org = OrgGrn::new(ACME);
        for id in ["link-scoped-", "link-scoped-admin-x"] {
            assert!(reserved(&org, &format!("grn:acme/iam/policy/{id}")), "{id}");
        }
        for id in ["link-scope-x", "link-scopedx", "scoped-admin-x"] {
            assert!(
                !reserved(&org, &format!("grn:acme/iam/policy/{id}")),
                "{id}"
            );
        }
    }

    #[test]
    fn a_body_names_a_scoped_identifier_only_when_the_team_or_project_holds_its_own_role() {
        let org = OrgGrn::new(ACME);
        let grn = scoped_link_policy(&org, Role::Admin, ENG, ENG);
        assert!(names_link(&org, &grn, &scoped(Role::Admin, ENG, ENG)));
        let project = scoped_link_policy(&org, Role::Member, WEB, WEB);
        assert!(names_link(&org, &project, &scoped(Role::Member, WEB, WEB)));

        let own = scoped(Role::Admin, ENG, ENG);
        // Under another identifier than the one the fields compute.
        for other in [
            scoped(Role::Member, ENG, ENG),
            scoped(Role::Admin, WEB, WEB),
            Content::Guardrail("forbid (principal, action, resource);".to_owned()),
        ] {
            assert!(!names_link(&org, &grn, &other), "{other:?}");
        }
        // Under the identifier its own fields compute, so that only
        // what the form admits refuses it: a team or a project holds
        // the role on itself and nothing else does.
        let user = ("Iam::User", LEE);
        let team_of_project = ("Iam::Team", WEB.1);
        for (principal, resource) in [
            (ENG, ("Iam::Team", "grn:acme/iam/group/ops")),
            (ENG, WEB),
            (team_of_project, WEB),
            (user, ENG),
            (("Iam::Bot", LEE), ENG),
            (user, user),
            (("Iam::Org", ACME), ("Iam::Org", ACME)),
        ] {
            let held = scoped(Role::Admin, principal, resource);
            let id = scoped_link_policy(&org, Role::Admin, principal, resource);
            assert!(!names_link(&org, &id, &held), "{held:?}");
        }
        let in_org_scope = Content::RoleLink {
            role: Role::Admin,
            scope: RoleScope::Organization,
            principal: (user.0.to_owned(), user.1.to_owned()),
            resource: ("Iam::Org".to_owned(), ACME.to_owned()),
        };
        let id = scoped_link_policy(&org, Role::Admin, user, ("Iam::Org", ACME));
        assert!(!names_link(&org, &id, &in_org_scope));
        // The same body under the identifier of a member's link.
        let members = link_policy(&org, Role::Admin, ENG.1);
        assert!(!names_link(&org, &members, &own));
    }

    const ORG: (&str, &str) = ("Iam::Org", ACME);

    fn team_grant(role: Role, team: (&str, &str), on: (&str, &str)) -> Content {
        Content::RoleLink {
            role,
            scope: if on.0 == "Iam::Org" {
                RoleScope::Organization
            } else {
                RoleScope::TeamOrProject
            },
            principal: (team.0.to_owned(), team.1.to_owned()),
            resource: (on.0.to_owned(), on.1.to_owned()),
        }
    }

    /// The hex is the SHA-256 of the five length-prefixed fields of
    /// ADR-0163, as a scoped link's, under the prefix ADR-0363 gives a
    /// team's grant; the platform recomputes it in Go.
    #[test]
    fn a_team_grants_identifier_is_fixed_to_the_hash_of_its_five_fields() {
        let org = OrgGrn::new(ACME);
        assert_eq!(
            team_link_policy(&org, Role::Admin, ENG.1, ORG),
            "grn:acme/iam/policy/link-team-admin-b5f57e18b19e9ffc2d946f3452165134"
        );
        assert_ne!(
            team_link_policy(&org, Role::Admin, ENG.1, ORG),
            scoped_link_policy(&org, Role::Admin, ENG, ORG),
            "the same fields under another kind are another identifier"
        );
        assert!(reserved(
            &org,
            &team_link_policy(&org, Role::Member, ENG.1, WEB)
        ));
        assert!(!reserved(&org, "grn:acme/iam/policy/link-teamx"));
    }

    #[test]
    fn a_body_names_a_team_grant_only_for_a_team_of_the_organization_on_it_or_its_project() {
        let org = OrgGrn::new(ACME);
        // Control: on the organization and on a project, as admin and
        // as member.
        for (role, on) in [(Role::Admin, ORG), (Role::Member, WEB)] {
            let id = team_link_policy(&org, role, ENG.1, on);
            assert!(names_link(&org, &id, &team_grant(role, ENG, on)), "{on:?}");
        }
        // Each under the identifier its own fields compute, so that
        // only the form refuses it.
        let globex_team = ("Iam::Team", "grn:globex/iam/group/eng");
        let globex_web = ("Iam::Project", "grn:globex/iam/project/web");
        for (role, principal, on) in [
            (Role::Owner, ENG, ORG),
            (Role::Worker, ENG, ORG),
            (Role::Admin, ("Iam::User", LEE), ORG),
            (Role::Admin, WEB, ORG),
            (Role::Admin, globex_team, ORG),
            (Role::Admin, ENG, globex_web),
            (Role::Admin, ENG, ("Iam::Team", "grn:acme/iam/group/ops")),
            (Role::Admin, ENG, ("Iam::Org", "grn:root/iam/org/globex")),
        ] {
            let id = team_link_policy(&org, role, principal.1, on);
            let body = team_grant(role, principal, on);
            assert!(!names_link(&org, &id, &body), "{body:?}");
        }
        // Another role than the identifier's.
        let admin = team_link_policy(&org, Role::Admin, ENG.1, ORG);
        assert!(!names_link(
            &org,
            &admin,
            &team_grant(Role::Member, ENG, ORG)
        ));
    }
}
