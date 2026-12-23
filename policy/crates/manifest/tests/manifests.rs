#![cfg(test)]

use manifest::{Manifests, Writer};

const IAM: &str = include_str!("../../../schema/iam.cedarschema");
const CODEHUB: &str = include_str!("../../../schema/codehub.cedarschema");

/// The type line of codehub's repository, and the same line followed
/// by a second type, the shape a test needs to put two types of one
/// service side by side.
const REPO: &str =
    "@grn(\"repo\") @caller(\"codehub\")\n  entity Repo in [Iam::Org] { org: Iam::Org };";
const REPO_AND_MIRROR: &str = "@grn(\"repo\") @caller(\"codehub\")\n  entity Repo in [Iam::Org] { org: Iam::Org };\n  @grn(\"mirror\") @caller(\"codehub\")\n  entity Mirror in [Iam::Org] { org: Iam::Org };";

/// The shipped manifests with one line of codehub's changed. `from` must
/// exist, so a test cannot pass on a replacement that matched nothing.
fn codehub_with(from: &str, to: &str) -> Manifests {
    assert!(CODEHUB.contains(from), "codehub no longer holds {from:?}");
    Manifests::from_sources(&[IAM, &CODEHUB.replacen(from, to, 1)]).unwrap()
}

/// The shipped manifests with one line of the platform's changed, by
/// the same rule as [`codehub_with`].
fn iam_with(from: &str, to: &str) -> Manifests {
    assert!(IAM.contains(from), "iam no longer holds {from:?}");
    Manifests::from_sources(&[&IAM.replacen(from, to, 1), CODEHUB]).unwrap()
}

#[test]
fn the_shipped_manifests_break_no_rule() {
    let manifests = Manifests::load().unwrap();

    assert_eq!(manifests.problems(), Vec::<String>::new());
    let names: Vec<_> = manifests.services().iter().map(|s| &s.name).collect();
    assert_eq!(names, ["iam", "codehub", "sandbox"]);
}

#[test]
fn a_grn_segment_used_twice_in_a_service_is_named() {
    let manifests = codehub_with(
        REPO,
        &REPO_AND_MIRROR.replacen(r#"@grn("mirror")"#, r#"@grn("repo")"#, 1),
    );

    let problems = manifests.problems();
    assert_eq!(problems.len(), 1, "{problems:?}");
    assert!(problems[0].contains("Codehub::Repo"), "{problems:?}");
    assert!(problems[0].contains("used twice"), "{problems:?}");
}

#[test]
fn a_grn_segment_that_is_not_a_slug_is_named() {
    let manifests = codehub_with(r#"@grn("repo")"#, r#"@grn("Repo_1")"#);

    let problems = manifests.problems();
    assert_eq!(problems.len(), 1, "{problems:?}");
    assert!(problems[0].contains("not a slug"), "{problems:?}");
}

#[test]
fn a_type_without_a_caller_is_named() {
    let manifests = codehub_with(r#"@grn("repo") @caller("codehub")"#, r#"@grn("repo")"#);

    let problems = manifests.problems();
    assert_eq!(problems, ["Codehub::Repo: no @caller"]);
}

#[test]
fn an_action_that_is_not_type_verb_is_named() {
    // A bare verb, the hyphen form ADR-0143 wrote, a second dot, and a
    // role group with no name.
    for refused in [
        "read",
        "repo-read",
        "repo.read.all",
        "role-",
        "repo_image.pull",
    ] {
        let manifests = codehub_with(
            r#"action "repo.run", "repo.release", "repo.delete", "repo.propose""#,
            &format!(r#"action "{refused}", "repo.release", "repo.delete", "repo.propose""#),
        );

        let problems = manifests.problems();
        assert_eq!(problems.len(), 1, "{refused}: {problems:?}");
        assert!(
            problems[0].contains(&format!("{refused:?}")),
            "{refused}: {problems:?}"
        );
    }
    // Control: the accepted forms, with a role group. The shipped
    // `<type>.*` groups are the control for the group form.
    let manifests = codehub_with(
        r#"action "repo.run", "repo.release", "repo.delete", "repo.propose""#,
        r#"action "repo.run", "repo.release", "repo.delete", "repo.propose", "role-viewer""#,
    );
    assert_eq!(manifests.problems(), Vec::<String>::new());
}

#[test]
fn a_type_group_missing_one_of_its_types_actions_is_named() {
    let manifests = iam_with(
        r#"action "org.delete" in ["org.*"]"#,
        r#"action "org.delete""#,
    );

    assert_eq!(
        manifests.problems(),
        ["iam:org.*: iam:org.delete is not in its group"]
    );
}

#[test]
fn a_type_group_holding_an_action_of_another_type_is_named() {
    let manifests = iam_with(
        "  action \"bot.watch\" in [\"role-bot-owner\"]\n",
        "  action \"bot.watch\" in [\"role-bot-owner\", \"org.*\"]\n",
    );

    assert_eq!(
        manifests.problems(),
        ["iam:org.*: holds iam:bot.watch, which is not of type org"]
    );
}

#[test]
fn a_group_is_no_wider_than_its_type_even_where_a_prefix_would_match() {
    // `bot-template.read` is not of type `bot`, whatever a prefix
    // match on `bot` says, so `bot.*` may not hold it.
    let manifests = iam_with(
        r#"action "bot-template.read", "execution-profile.read""#,
        r#"action "bot.*";
  action "bot-template.read", "execution-profile.read""#,
    );
    assert!(
        manifests
            .problems()
            .iter()
            .all(|p| !p.contains("bot-template.read")),
        "{:?}",
        manifests.problems()
    );
}

#[test]
fn a_service_declared_by_two_manifests_is_named() {
    let again = CODEHUB.replacen("namespace Codehub", "namespace Other", 1);
    let again = again.replace("Codehub", "Other");
    let manifests = Manifests::from_sources(&[IAM, CODEHUB, &again]).unwrap();

    let problems = manifests.problems();
    assert!(
        problems.iter().any(|p| p.contains("declared twice")),
        "{problems:?}"
    );
}

#[test]
fn a_manifest_declaring_two_namespaces_is_refused() {
    let two = format!("{CODEHUB}\n@service(\"extra\")\nnamespace Extra {{}}\n");

    assert!(Manifests::from_sources(&[IAM, &two]).is_err());
}

#[test]
fn a_namespace_without_a_service_is_refused() {
    let anonymous = CODEHUB.replacen("@service(\"codehub\")\n", "", 1);

    assert!(Manifests::from_sources(&[IAM, &anonymous]).is_err());
}

#[test]
fn an_action_is_its_service_and_its_name_and_nothing_else() {
    let manifests = Manifests::load().unwrap();

    assert_eq!(
        manifests.action("iam:org.read").unwrap().to_string(),
        r#"Iam::Action::"org.read""#
    );
    assert_eq!(
        manifests.action("codehub:repo.read").unwrap().to_string(),
        r#"Codehub::Action::"repo.read""#
    );
    // Controls: no service, the unqualified form of a declared name, the
    // hyphen and old colon forms, a service no manifest declares, and
    // a name its service lacks.
    for refused in [
        "org.read",
        "org:read",
        "iam:org-read",
        "billing:org.read",
        "iam:no-such",
    ] {
        assert!(manifests.action(refused).is_err(), "{refused} resolved");
    }
}

#[test]
fn a_caller_owns_the_types_whose_annotation_names_it() {
    let manifests = Manifests::load().unwrap();

    assert!(manifests.owns("platform", "Iam::Org"));
    assert!(!manifests.owns("platform", "Iam::Policy"));
    assert!(!manifests.owns("platform", "Org"));
    assert!(!manifests.owns("someone-else", "Iam::Org"));
    let policy = manifests
        .services()
        .iter()
        .flat_map(|s| &s.entity_types)
        .find(|t| t.name == "Iam::Policy")
        .unwrap();
    assert_eq!(policy.writer, Writer::Nobody);
}

#[test]
fn what_an_action_applies_to_is_read_and_a_group_applies_to_nothing() {
    let manifests = Manifests::load().unwrap();
    let iam = &manifests.services()[0];

    let read = iam
        .actions
        .iter()
        .find(|a| a.name == "iam:org.read")
        .unwrap();
    let applies = read.applies_to.as_ref().unwrap();
    assert!(applies.resources.contains(&"Iam::Org".to_owned()));
    assert!(read.parents.contains(&"iam:org.*".to_owned()));
    let group = iam
        .actions
        .iter()
        .find(|a| a.name == "iam:role-owner")
        .unwrap();
    assert!(group.applies_to.is_none());
}

/// The ten operations migration 000072 lets a hosted operator hold
/// (ADR-0146), and no other action in the manifests.
#[test]
fn an_operator_may_hold_the_ten_delegable_operations_and_no_other_action() {
    const TEN: [&str; 10] = [
        "iam:bot.create",
        "iam:bot.configure",
        "iam:bot.activate",
        "iam:bot.recover",
        "iam:bot-template.read",
        "iam:bot-template.publish",
        "iam:execution-profile.read",
        "iam:bot.execution-read",
        "iam:operator.read",
        "iam:bot.replace",
    ];
    let manifests = Manifests::load().unwrap();

    let delegable: Vec<&str> = manifests
        .services()
        .iter()
        .flat_map(|service| &service.actions)
        .map(|action| action.name.as_str())
        .filter(|name| manifests.delegable(name))
        .collect();
    let mut found = delegable.clone();
    found.sort_unstable();
    found.dedup();
    let mut expected = TEN.to_vec();
    expected.sort_unstable();
    assert_eq!(found, expected);

    for not in [
        "iam:bot.read",
        "iam:message.send",
        "iam:role-owner",
        "nope:x.y",
    ] {
        assert!(!manifests.delegable(not), "{not}");
    }
}

#[test]
fn a_grn_names_the_entity_type_its_service_and_last_type_segment_declare() {
    let manifests = Manifests::load().unwrap();
    let of = |grn: &str| manifests.entity_type_of_grn(grn).map(str::to_owned);

    assert_eq!(of("grn:acme/codehub/repo/4821").unwrap(), "Codehub::Repo");
    assert_eq!(of("grn:acme/iam/user/lee").unwrap(), "Iam::User");
    assert_eq!(of("grn:root/iam/org/acme").unwrap(), "Iam::Org");
    // A name under ancestor pairs is the entity type of its last pair.
    assert_eq!(of("grn:acme/iam/project/web/bot/b1").unwrap(), "Iam::Bot");
    assert_eq!(
        of("grn:acme/codehub/repo/4821#src/a").unwrap(),
        "Codehub::Repo"
    );
    // Controls: what no manifest declares, and what is no GRN.
    for grn in [
        "grn:acme/billing/invoice/1",
        "grn:acme/codehub/branch/main",
        "grn:acme/codehub/repo",
        "grn:acme/codehub/repo/4821/branch",
        "acme/codehub/repo/4821",
        "",
    ] {
        assert!(of(grn).is_err(), "{grn:?} resolved to {:?}", of(grn));
    }
}
