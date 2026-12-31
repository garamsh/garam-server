#![cfg(test)]

mod fixture;

use std::collections::{BTreeMap, BTreeSet};
use std::fs;

use decision::{Outcome, Role, RoleScope};
use fixture::{ACME, API, BOT, ENG, KIM, LEE, WEB, World, evaluation, link, policy};

const ROLE_GO: &str = concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/../../../platform/internal/org/role.go"
);

/// Where the platform lists the actions the schema declares and no
/// operation asks yet, which role.go therefore does not define.
const UNASKED_GO: &str = concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/../../../platform/internal/org/unasked.go"
);

/// Where the constants role.go takes from the document package stand.
const DOCUMENT_GO: &str = concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/../../../platform/internal/document/document.go"
);

/// What platform/internal/org/role.go grants, read as text: the
/// platform's package is internal, so nothing outside its module can
/// import it. Roles leave the platform in #1689's fourth slice, which
/// removes this table and `tooling/ci/modules`' `policy platform` row.
struct RoleTable {
    /// Every `Action…` constant, by identifier.
    actions: BTreeMap<String, String>,
    /// Each role's patterns, by its name in the `Role.Actions` switch.
    roles: BTreeMap<String, Vec<String>>,
}

fn quoted(text: &str) -> Option<&str> {
    text.split('"').nth(1)
}

fn identifiers(text: &str) -> impl Iterator<Item = &str> {
    text.split(|c: char| !c.is_alphanumeric())
        .filter(|word| word.starts_with("Action") && word.len() > "Action".len())
}

/// The `Action…` constants of a Go source, each with what it is set to.
fn action_constants(source: &str) -> impl Iterator<Item = (&str, &str)> {
    source.lines().filter_map(|line| {
        let (name, value) = line.trim().split_once(" = ")?;
        let name = name.trim();
        (name.starts_with("Action") && !name.contains(' ')).then_some((name, value))
    })
}

fn block<'a>(source: &'a str, opening: &str) -> &'a str {
    let (_, rest) = source
        .split_once(opening)
        .unwrap_or_else(|| panic!("the source no longer holds {opening}"));
    rest.split_once("\n}")
        .unwrap_or_else(|| panic!("{opening} has no end"))
        .0
}

/// The actions of unasked.go, one quoted name on each line.
fn unasked() -> Vec<String> {
    let source = fs::read_to_string(UNASKED_GO).expect("unasked.go is readable");
    block(&source, "var unasked = []string{")
        .lines()
        .filter_map(quoted)
        .map(String::from)
        .collect()
}

impl RoleTable {
    fn read() -> Self {
        let source = fs::read_to_string(ROLE_GO).expect("role.go is readable");

        let document = fs::read_to_string(DOCUMENT_GO).expect("document.go is readable");
        let document: BTreeMap<&str, &str> = action_constants(&document)
            .filter_map(|(name, value)| Some((name, quoted(value)?)))
            .collect();

        let actions: BTreeMap<String, String> = action_constants(&source)
            .filter_map(|(name, value)| {
                let action = match value.strip_prefix("document.") {
                    Some(constant) => document
                        .get(constant)
                        .unwrap_or_else(|| panic!("document.go defines no {constant}")),
                    None => quoted(value)?,
                };
                Some((name.to_string(), action.to_string()))
            })
            .collect();

        let mut machine: BTreeMap<bool, Vec<String>> = BTreeMap::new();
        for row in block(&source, "member bool\n}{").lines() {
            let Some(action) = identifiers(row).next() else {
                continue;
            };
            let name = actions[action].clone();
            if row.contains("true") {
                machine.entry(true).or_default().push(name.clone());
            }
            machine.entry(false).or_default().push(name);
        }

        let mut codehub: BTreeMap<bool, Vec<String>> = BTreeMap::new();
        let rows = block(
            &source,
            "var codehubActions = []struct {\n\taction string\n\tmember bool\n}{",
        );
        for row in rows.lines() {
            let Some(action) = identifiers(row).next() else {
                continue;
            };
            let name = actions[action].clone();
            if row.contains("true") {
                codehub.entry(true).or_default().push(name.clone());
            }
            codehub.entry(false).or_default().push(name);
        }

        let mut roles = BTreeMap::new();
        let switch = block(&source, "func (r Role) Actions() []string {");
        for case in switch.split("case Role").skip(1) {
            let (name, body) = case.split_once(':').expect("a case holds a colon");
            let mut patterns: Vec<String> = identifiers(body)
                .map(|action| actions[action].clone())
                .collect();
            let wildcards = body.split('"').skip(1).step_by(2);
            patterns.extend(wildcards.map(String::from));
            if body.contains("machineActionsHeld(false)") {
                patterns.extend(machine[&false].iter().cloned());
            }
            if body.contains("machineActionsHeld(true)") {
                patterns.extend(machine[&true].iter().cloned());
            }
            if body.contains("codehubActionsHeld(false)") {
                patterns.extend(codehub[&false].iter().cloned());
            }
            if body.contains("codehubActionsHeld(true)") {
                patterns.extend(codehub[&true].iter().cloned());
            }
            roles.insert(name.to_string(), patterns);
        }

        Self { actions, roles }
    }

    fn patterns(&self, role: &str) -> &[String] {
        &self.roles[role]
    }
}

fn grants(patterns: &[String], action: &str) -> bool {
    patterns
        .iter()
        .any(|pattern| match pattern.strip_suffix('*') {
            Some(prefix) => action.starts_with(prefix),
            None => pattern == action,
        })
}

const ROLES: [(&str, Role); 3] = [
    ("Owner", Role::Owner),
    ("Admin", Role::Admin),
    ("Member", Role::Member),
];

#[test]
fn role_go_is_read_rather_than_parsed_into_nothing() {
    let table = RoleTable::read();

    assert!(table.actions.len() > 50, "{} actions", table.actions.len());
    assert_eq!(table.actions["ActionBotWatch"], "iam:bot.watch");
    assert_eq!(
        table.roles.keys().map(String::as_str).collect::<Vec<_>>(),
        vec!["Admin", "Member", "Owner"]
    );
    for (name, _) in ROLES {
        assert!(!table.patterns(name).is_empty(), "{name} parsed empty");
    }
    assert!(grants(table.patterns("Owner"), "iam:org.delete"));
    assert!(!grants(table.patterns("Admin"), "iam:org.delete"));
    assert!(grants(table.patterns("Member"), "iam:operator.read"));
    assert!(!grants(table.patterns("Member"), "iam:operator.register"));
}

#[test]
fn the_schema_names_every_action_the_platform_asks_or_lists_as_unasked_and_no_other() {
    let world = World::new();
    let table = RoleTable::read();

    let mut expected: BTreeSet<String> = table.actions.values().cloned().collect();
    for action in unasked() {
        assert!(
            expected.insert(action.clone()),
            "role.go defines {action}, so unasked.go must not list it"
        );
    }
    // No role.go constant: `iam:message.send` is the platform's own,
    // `iam:bot.activate` is a delegated operation no role holds, and
    // `iam:bot.host` is an installation's, by its owner's grant, and the
    // three a bot does on its PC are the platform's own, asked of the
    // organization's policy with the bot as principal (ADR-0248).
    // role.go defines `iam:permit.write` and `iam:audit.read`, so the
    // table already holds them.
    expected.insert("iam:message.send".to_string());
    expected.insert("iam:permit.write".to_string());
    expected.insert("iam:audit.read".to_string());
    expected.insert("iam:bot.activate".to_string());
    expected.insert("iam:bot.host".to_string());
    expected.insert("iam:bot.tool-call".to_string());
    expected.insert("iam:bot.site-reach".to_string());
    expected.insert("iam:bot.secret-use".to_string());
    // The sandbox service's, which an outside service asks and no role holds: an
    // organization allows a caller by a `permit` (ADR-0348).
    for action in [
        "exec",
        "pause",
        "restart",
        "terminal",
        "wake",
        "file-read",
        "file-write",
        "port-close",
        "port-expose",
        "port-list",
    ] {
        expected.insert(format!("sandbox:sandbox.{action}"));
    }

    let declared: BTreeSet<String> = world
        .engine
        .manifests()
        .services()
        .iter()
        .flat_map(|service| &service.actions)
        .filter(|action| action.applies_to.is_some())
        .map(|action| action.name.clone())
        .collect();

    assert_eq!(declared, expected);
}

#[test]
fn each_organization_role_grants_exactly_what_role_go_grants() {
    let world = World::new();
    let table = RoleTable::read();

    for (name, role) in ROLES {
        let policies = world.compose(&[link(role, RoleScope::Organization, LEE, ACME)], &[]);
        let patterns = table.patterns(name);
        let mut granted = 0;
        for action in table.actions.values() {
            let decision = world.ask(&policies, LEE, action, ACME);
            let expected = if grants(patterns, action) {
                granted += 1;
                Outcome::Allow
            } else {
                Outcome::Deny
            };
            assert_eq!(decision.outcome, expected, "{name} on {action}");
        }
        assert!(granted > 0, "{name} granted nothing");
    }
}

#[test]
fn no_role_reaches_bot_watch_and_a_grant_written_for_it_does() {
    let world = World::new();
    let owner = link(Role::Owner, RoleScope::Organization, LEE, ACME);

    let policies = world.compose(std::slice::from_ref(&owner), &[]);
    let refused = world.ask(&policies, LEE, "iam:bot.watch", BOT);
    assert_eq!(refused.outcome, Outcome::Deny);

    let watch = policy(
        "lee-watches",
        r#"permit (
            principal == Iam::User::"grn:acme/iam/user/lee",
            action == Iam::Action::"bot.watch",
            resource
        );"#,
    );
    let policies = world.compose(&[owner], &[watch]);
    let control = world.ask(&policies, LEE, "iam:bot.watch", BOT);
    assert_eq!(control.outcome, Outcome::Allow);
}

#[test]
fn writing_a_permit_is_the_owners_and_no_lesser_role_holds_it() {
    let world = World::new();

    for (name, role, outcome) in [
        ("Owner", Role::Owner, Outcome::Allow),
        ("Admin", Role::Admin, Outcome::Deny),
        ("Member", Role::Member, Outcome::Deny),
    ] {
        let policies = world.compose(&[link(role, RoleScope::Organization, LEE, ACME)], &[]);

        let permit = world.ask(&policies, LEE, "iam:permit.write", ACME);
        assert_eq!(permit.outcome, outcome, "{name} on permit.write");

        // Control: an admin holds the rest of `policy.*`, so the refusal
        // above is the action's place outside the group.
        let create = world.ask(&policies, LEE, "iam:policy.create", ACME);
        let created = if name == "Member" {
            Outcome::Deny
        } else {
            Outcome::Allow
        };
        assert_eq!(create.outcome, created, "{name} on policy.create");
    }
}

#[test]
fn codehub_run_release_and_delete_are_for_administrators_and_org_delete_for_owners() {
    let world = World::new();

    for (name, role, run, org_delete) in [
        ("Owner", Role::Owner, Outcome::Allow, Outcome::Allow),
        ("Admin", Role::Admin, Outcome::Allow, Outcome::Deny),
        ("Member", Role::Member, Outcome::Deny, Outcome::Deny),
    ] {
        let policies = world.compose(&[link(role, RoleScope::Organization, LEE, ACME)], &[]);

        for (action, outcome) in [
            ("codehub:repo.run", run),
            ("codehub:repo.release", run),
            ("codehub:repo.propose", run),
            ("codehub:repo.delete", run),
            ("codehub:org.delete", org_delete),
        ] {
            let decision = world.ask(&policies, LEE, action, ACME);
            assert_eq!(decision.outcome, outcome, "{name} on {action}");
        }
        // Control: every role reaches codehub in its organization.
        let used = world.ask(&policies, LEE, "codehub:org.use", ACME);
        assert_eq!(used.outcome, Outcome::Allow, "{name} on org.use");
    }
}

#[test]
fn codehub_images_are_held_as_the_repository_is_and_secrets_by_administrators() {
    let world = World::new();

    for (name, role, pull, push, secrets) in [
        (
            "Owner",
            Role::Owner,
            Outcome::Allow,
            Outcome::Allow,
            Outcome::Allow,
        ),
        (
            "Admin",
            Role::Admin,
            Outcome::Allow,
            Outcome::Allow,
            Outcome::Allow,
        ),
        (
            "Member",
            Role::Member,
            Outcome::Allow,
            Outcome::Deny,
            Outcome::Deny,
        ),
    ] {
        let policies = world.compose(&[link(role, RoleScope::Organization, LEE, ACME)], &[]);

        for (action, outcome) in [
            ("codehub:repo.image_pull", pull),
            ("codehub:repo.image_push", push),
            ("codehub:repo.secrets", secrets),
        ] {
            let decision = world.ask(&policies, LEE, action, ACME);
            assert_eq!(decision.outcome, outcome, "{name} on {action}");
        }
    }
    // An action no manifest declares is still no question.
    let unknown = evaluation(LEE, "codehub:repo.image_delete", ACME);
    assert!(world.engine.request(&unknown).is_err());
}

#[test]
fn a_type_group_names_its_type_and_no_prefix_of_it() {
    let table = RoleTable::read();

    // The administrator's `iam:policy.*` is not a prefix of
    // `iam:permit.write`, and the control is the group's own action.
    assert!(!grants(table.patterns("Admin"), "iam:permit.write"));
    assert!(grants(table.patterns("Admin"), "iam:policy.create"));
    // `iam:bot.*` is not a prefix of an `bot-template` action, and
    // the control is an action of type `bot`.
    let bot = ["iam:bot.*".to_string()];
    assert!(!grants(&bot, "iam:bot-template.read"));
    assert!(grants(&bot, "iam:bot.read"));
}

#[test]
fn every_organization_role_reaches_what_the_organization_contains() {
    let world = World::new();

    for (name, role) in ROLES {
        let policies = world.compose(&[link(role, RoleScope::Organization, LEE, ACME)], &[]);
        for (action, what) in [
            ("iam:bot.read", BOT),
            ("iam:group.read", ENG),
            ("iam:project.read", WEB),
        ] {
            let decision = world.ask(&policies, LEE, action, what);
            assert_eq!(decision.outcome, Outcome::Allow, "{name} on {action}");
        }
    }
}

#[test]
fn every_scoped_role_reaches_its_team_and_no_member_bot() {
    let world = World::new();

    for (name, role) in ROLES {
        let policies = world.compose(&[link(role, RoleScope::TeamOrProject, LEE, ENG)], &[]);

        let control = world.ask(&policies, LEE, "iam:group.read", ENG);
        assert_eq!(control.outcome, Outcome::Allow, "{name} on its team");

        let refused = world.ask(&policies, LEE, "iam:bot.read", BOT);
        assert_eq!(refused.outcome, Outcome::Deny, "{name} on a member bot");
    }
}

#[test]
fn every_scoped_role_reaches_its_project_and_no_other() {
    let world = World::new();

    for (name, role) in ROLES {
        let policies = world.compose(&[link(role, RoleScope::TeamOrProject, LEE, WEB)], &[]);

        let control = world.ask(&policies, LEE, "iam:project.read", WEB);
        assert_eq!(control.outcome, Outcome::Allow, "{name} on its project");

        let refused = world.ask(&policies, LEE, "iam:project.read", API);
        assert_eq!(refused.outcome, Outcome::Deny, "{name} on another");
    }
}

#[test]
fn a_team_holds_every_template_for_its_members_and_no_one_else() {
    let world = World::new();

    for (name, role) in ROLES {
        let organization = link(role, RoleScope::Organization, ENG, ACME);
        let scoped = link(role, RoleScope::TeamOrProject, ENG, ENG);
        for (grant, action, what) in [
            (organization, "iam:org.read", ACME),
            (scoped, "iam:group.read", ENG),
        ] {
            let policies = world.compose(&[grant], &[]);

            let member = world.ask(&policies, KIM, action, what);
            assert_eq!(member.outcome, Outcome::Allow, "{name} on {action}");

            let outsider = world.ask(&policies, LEE, action, what);
            assert_eq!(outsider.outcome, Outcome::Deny, "{name} on {action}");
        }
    }
}

#[test]
fn a_direct_link_names_its_subject_alone() {
    let world = World::new();
    let policies = world.compose(
        &[link(Role::Member, RoleScope::Organization, LEE, ACME)],
        &[],
    );

    let named = world.ask(&policies, LEE, "iam:org.read", ACME);
    assert_eq!(named.outcome, Outcome::Allow);

    let other = world.ask(&policies, KIM, "iam:org.read", ACME);
    assert_eq!(other.outcome, Outcome::Deny);
}
