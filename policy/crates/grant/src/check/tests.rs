use super::*;
use crate::choices::{Condition, Named, Target};

const ORG: &str = "grn:root/iam/org/acme";
const LEE: &str = "grn:acme/iam/user/lee";
const BOT: &str = "grn:acme/iam/bot/helper";
const TEAM: &str = "grn:acme/iam/team/core";
const DOC: &str = "grn:acme/iam/document/handbook";
const INSTALLATION: &str = "grn:acme/iam/installation/codehub";

fn named(kind: &str, id: &str) -> Named {
    Named {
        r#type: kind.to_owned(),
        id: id.to_owned(),
    }
}

fn org() -> OrgGrn {
    OrgGrn::new(ORG)
}

struct Fixture {
    engine: Engine,
    org: OrgGrn,
    right: PermitRight,
}

fn fixture() -> Fixture {
    Fixture {
        engine: Engine::load().unwrap(),
        org: org(),
        right: PermitRight::assumed(org()),
    }
}

impl Fixture {
    fn checked(&self, text: &str) -> Checked<'_> {
        if text.contains("forbid") {
            Checked::Guardrail(&self.org)
        } else {
            Checked::Permit(&self.right)
        }
    }

    fn text(&self, text: &str) -> Report {
        check(&self.engine, self.checked(text), Draft::Text(text)).unwrap()
    }

    /// The choices a text the write takes reads as.
    fn read(&self, text: &str) -> Option<Choices> {
        let report = self.text(text);
        assert_eq!(report.problems, Vec::new(), "{text}");
        report.choices
    }
}

fn organization() -> Target {
    Target::Within(named("Iam::Org", ORG))
}

/// The policies ADR-0427 item 8 names, each read as choices.
#[test]
fn the_policies_the_platform_and_the_console_write_read_as_choices() {
    let fixture = fixture();
    let members = format!(
        r#"permit (principal is Iam::User in Iam::OrgMembers::"{ORG}", action in [Iam::Action::"document.read", Iam::Action::"document.comment"], resource in Iam::Org::"{ORG}");"#
    );
    let choices = fixture.read(&members).unwrap();
    assert_eq!(
        choices,
        Choices {
            who: vec![Target::KindWithin(
                "Iam::User".to_owned(),
                named("Iam::OrgMembers", ORG)
            )],
            actions: vec![
                "iam:document.read".to_owned(),
                "iam:document.comment".to_owned()
            ],
            r#where: vec![organization()],
            when: Vec::new(),
        }
    );
    for text in [
        // One action in a list, as the platform writes a role with one.
        format!(
            r#"permit (principal == Iam::User::"{LEE}", action in [Iam::Action::"document.read"], resource in Iam::Document::"{DOC}");"#
        ),
        format!(
            r#"permit (principal, action == Iam::Action::"document.read", resource == Iam::Document::"{DOC}");"#
        ),
        format!(
            r#"permit (principal is Iam::Bot, action == Iam::Action::"bot.watch", resource is Iam::Bot in Iam::Org::"{ORG}");"#
        ),
        // The grants an app's installation writes.
        format!(
            r#"permit (principal in Iam::Installation::"{INSTALLATION}", action == Iam::Action::"message.send", resource in Iam::Org::"{ORG}");"#
        ),
        format!(
            r#"permit (principal == Iam::Installation::"{INSTALLATION}", action == Iam::Action::"bot.host", resource == Iam::Installation::"{INSTALLATION}");"#
        ),
        r#"forbid (principal, action == Iam::Action::"bot.tool-call", resource) when { context.tool == "shell" };"#.to_owned(),
        format!(
            r#"forbid (principal, action == Iam::Action::"bot.site-reach", resource == Iam::Bot::"{BOT}") when {{ context.site == "paste.example" }};"#
        ),
        format!(
            r#"permit (principal == Iam::Bot::"{BOT}", action == Iam::Action::"bot.secret-use", resource == Iam::Bot::"{BOT}") when {{ context.secret == "a \"quoted\" name" }};"#
        ),
        r#"forbid (principal, action, resource);"#.to_owned(),
    ] {
        assert!(fixture.read(&text).is_some(), "{text}");
    }
}

#[test]
fn what_the_lists_cannot_say_is_text_alone() {
    let fixture = fixture();
    for text in [
        format!(
            r#"forbid (principal, action, resource in Iam::Document::"{DOC}") unless {{ principal == Iam::User::"{LEE}" }};"#
        ),
        r#"forbid (principal is Iam::Bot, action == Iam::Action::"bot.watch", resource) when { principal.org == resource.org };"#.to_owned(),
        r#"forbid (principal, action == Iam::Action::"repo.write", resource) when { context has path && context.path like "docs/*" };"#.to_owned()
            .replace("Iam::Action::\"repo.write\"", "Codehub::Action::\"repo.write\""),
        format!(
            r#"permit (principal, action in Iam::Action::"role-member", resource in Iam::Org::"{ORG}");"#
        ),
    ] {
        assert_eq!(fixture.read(&text), None, "{text}");
    }
}

/// A condition the reader does not know leaves no choices, never a
/// smaller policy.
#[test]
fn a_condition_the_reader_does_not_know_is_never_dropped() {
    let fixture = fixture();
    let scope = format!(
        r#"forbid (principal, action == Iam::Action::"bot.tool-call", resource == Iam::Bot::"{BOT}")"#
    );
    let user = format!(r#"principal == Iam::User::"{LEE}""#);
    let other = format!(r#"principal == Iam::User::"{BOT}x""#);
    for condition in [
        r#"unless { context.tool == "shell" }"#.to_owned(),
        r#"when { context.tool != "shell" }"#.to_owned(),
        r#"when { "shell" == context.tool }"#.to_owned(),
        r#"when { context.tool == "shell" || context.tool == "git" }"#.to_owned(),
        r#"when { context.tool == "shell" && context.tool == "git" }"#.to_owned(),
        r#"when { context.tool like "sh*" }"#.to_owned(),
        r#"when { !(context.tool == "shell") }"#.to_owned(),
        r#"when { true }"#.to_owned(),
        r#"when { false }"#.to_owned(),
        r#"when { context has acted && context.acted }"#.to_owned(),
        r#"when { resource.org == resource.org }"#.to_owned(),
        r#"when { context.tool == "shell" } unless { context.tool == "git" }"#.to_owned(),
        r#"when { context.tool == "shell" } when { true }"#.to_owned(),
        // Alternatives that the written form keeps in the scope.
        format!("when {{ {user} }}"),
        format!("when {{ {user} || true }}"),
        format!("when {{ {user} || resource == Iam::Bot::\"{BOT}\" }}"),
        format!("when {{ {user} && {other} }}"),
        format!("when {{ {user} || {other} }} when {{ {user} || {other} }}"),
    ] {
        let text = format!("{scope} {condition};");
        let report = fixture.text(&text);
        assert_eq!(report.problems, Vec::new(), "{text}");
        assert_eq!(report.choices, None, "{text}");
        assert!(!report.text.is_empty(), "{text}");
    }
}

#[test]
fn a_comment_or_an_annotation_leaves_the_text_alone() {
    let fixture = fixture();
    let plain = r#"forbid (principal, action, resource);"#;
    assert!(fixture.read(plain).is_some());
    for text in [
        format!("// why\n{plain}"),
        format!("{plain} // why"),
        format!("@id(\"x\")\n{plain}"),
    ] {
        assert_eq!(fixture.read(&text), None, "{text}");
        assert!(fixture.text(&text).text.contains(plain.get(..6).unwrap()));
    }
    assert!(
        fixture
            .text(&format!("// why\n{plain}"))
            .text
            .contains("// why")
    );
    // Two slashes inside a string are no comment.
    let address = r#"forbid (principal, action == Iam::Action::"bot.site-reach", resource) when { context.site == "https://paste.example" };"#;
    assert!(fixture.read(address).is_some());
}

/// The console shows and compares the laid out text in place of the
/// stored one, so the layout may move nothing but white space.
#[test]
fn the_layout_keeps_what_the_text_says_and_its_comments() {
    let fixture = fixture();
    let stored = format!(
        "// head\nforbid (principal, action == Iam::Action::\"bot.site-reach\", resource) // tail\nwhen {{ context.site == \"https://a  b.example\" || context.site == \"https://c.example\" }} unless {{ principal in Iam::Org::\"{ORG}\" }};"
    );

    let report = fixture.text(&stored);
    assert_eq!(report.problems, Vec::new());
    assert!(
        report.text.lines().count() > stored.lines().count(),
        "{}",
        report.text
    );
    for kept in ["// head", "// tail", "\"https://a  b.example\""] {
        assert!(report.text.contains(kept), "{kept}: {}", report.text);
    }
    assert_eq!(
        parsed(&report.text).unwrap().to_json().unwrap(),
        parsed(&stored).unwrap().to_json().unwrap(),
    );
    assert_eq!(fixture.text(&report.text).text, report.text);
}

#[test]
fn choices_are_written_and_read_back_as_given() {
    let fixture = fixture();
    let who = vec![
        Target::One(named("Iam::User", LEE)),
        Target::Within(named("Iam::Team", TEAM)),
    ];
    let documents = vec![
        Target::One(named("Iam::Document", DOC)),
        Target::Kind("Iam::Document".to_owned()),
    ];
    for (permit, choices) in [
        (
            true,
            Choices {
                who: who.clone(),
                actions: vec!["iam:document.read".to_owned()],
                r#where: documents.clone(),
                when: Vec::new(),
            },
        ),
        (
            false,
            Choices {
                who: who.clone(),
                actions: Vec::new(),
                r#where: documents,
                when: Vec::new(),
            },
        ),
        (
            false,
            Choices {
                actions: vec!["iam:bot.tool-call".to_owned()],
                when: vec![Condition {
                    key: "tool".to_owned(),
                    value: "a \"b\"\\ \n // c".to_owned(),
                }],
                ..Choices::default()
            },
        ),
        (
            true,
            Choices {
                who,
                actions: vec!["iam:document.read".to_owned()],
                r#where: vec![organization()],
                when: Vec::new(),
            },
        ),
    ] {
        let checked = if permit {
            Checked::Permit(&fixture.right)
        } else {
            Checked::Guardrail(&fixture.org)
        };
        let written = check(&fixture.engine, checked, Draft::Choices(&choices)).unwrap();
        assert_eq!(written.problems, Vec::new(), "{choices:?}");
        assert_eq!(written.choices.as_ref(), Some(&choices), "{}", written.text);
        let read = check(&fixture.engine, checked, Draft::Text(&written.text)).unwrap();
        assert_eq!(read.choices, Some(choices), "{}", written.text);
    }
}

#[test]
fn choices_a_write_refuses_answer_its_words_and_no_text() {
    let fixture = fixture();
    let elsewhere = Target::One(named("Iam::Document", "grn:globex/iam/document/plan"));
    for (choices, words) in [
        (
            Choices::default(),
            "the permit's resource scope names no entity of the organization",
        ),
        (
            Choices {
                r#where: vec![elsewhere],
                ..Choices::default()
            },
            "is not this organization's",
        ),
        (
            Choices {
                actions: vec!["iam:nothing.read".to_owned()],
                r#where: vec![organization()],
                ..Choices::default()
            },
            "is not an action",
        ),
        (
            Choices {
                r#where: vec![organization()],
                when: vec![Condition {
                    key: "tool == \"\" || true".to_owned(),
                    value: String::new(),
                }],
                ..Choices::default()
            },
            "is not a context key",
        ),
        (
            Choices {
                who: vec![Target::Kind("Iam::User || true".to_owned())],
                r#where: vec![organization()],
                ..Choices::default()
            },
            "is not an entity type",
        ),
    ] {
        let report = check(
            &fixture.engine,
            Checked::Permit(&fixture.right),
            Draft::Choices(&choices),
        )
        .unwrap();
        assert_eq!(report.problems.len(), 1, "{choices:?} {report:?}");
        assert!(report.problems[0].message.contains(words), "{report:?}");
        assert_eq!(report.problems[0].at, None);
        assert_eq!((report.choices, report.text.as_str()), (None, ""));
    }
}

/// A check says of a text what a write says of it, and where.
#[test]
fn a_problem_carries_the_writes_words_and_its_place() {
    let fixture = fixture();
    let broken = "forbid (principal,\n  action,\n  resource) when { context. };";
    let report = fixture.text(broken);
    assert_eq!(report.problems.len(), 1, "{report:?}");
    assert_eq!(
        report.problems[0].message,
        Body::guardrail(&fixture.engine, &fixture.org, broken)
            .unwrap_err()
            .to_string()
    );
    assert_eq!(report.problems[0].at.map(|(line, _)| line), Some(3));
    assert_eq!((report.choices, report.text.as_str()), (None, ""));

    let unknown = "forbid (principal,\n  action == Iam::Action::\"nothing.read\",\n  resource);";
    let report = fixture.text(unknown);
    assert!(!report.problems.is_empty());
    assert!(
        report.problems[0]
            .message
            .starts_with("the policy does not fit the schema: "),
        "{report:?}"
    );
    assert_eq!(report.problems[0].at.map(|(line, _)| line), Some(2));

    let foreign =
        r#"forbid (principal == Iam::Bot::"grn:globex/iam/bot/other", action, resource);"#;
    let report = fixture.text(foreign);
    assert_eq!(
        report.problems[0].message,
        Body::guardrail(&fixture.engine, &fixture.org, foreign)
            .unwrap_err()
            .to_string()
    );
}

/// The longest and deepest texts a write takes are checked on a stack
/// smaller than the one a request runs on.
#[test]
fn what_a_write_takes_is_checked_without_overflowing() {
    let checking = std::thread::Builder::new()
        .stack_size(1024 * 1024)
        .spawn(|| {
            let fixture = fixture();
            let head = "forbid (principal, action, resource) when { ";
            for (opening, term, closing) in [
                ("1", "+1", " == 1 };"),
                ("true", "&&true", " };"),
                ("true", "||true", " };"),
                ("principal", ".a", " == 1 };"),
                ("\"\"", ".contains(1)", " };"),
                ("!!!!true", " ", " };"),
            ] {
                let terms = (4000 - head.len()) / term.len();
                let text = format!("{head}{opening}{}{closing}", term.repeat(terms));
                let report = fixture.text(&text);
                assert_eq!(report.choices, None, "{term}");
            }
        })
        .unwrap();
    checking.join().unwrap();
}

/// ADR-0473 decision 4: what a permit gives is each action on each
/// entity it names, and nothing is told of one that asks more of a
/// request or leaves a part open.
#[test]
fn a_permit_gives_each_action_on_each_entity_it_names() {
    let fixture = fixture();
    let readings = crate::Readings::default();
    let gives = |text: &str| {
        let content = crate::Content::Permit(text.to_owned());
        let reading = readings.of(&fixture.engine, &fixture.org, &content);
        reading
            .choices
            .as_ref()
            .and_then(|choices| crate::gives(&fixture.engine, choices))
    };
    let team = format!("principal in Iam::Team::\"{TEAM}\"");
    let read = "action == Iam::Action::\"document.read\"";
    let doc = format!("resource == Iam::Document::\"{DOC}\"");

    assert_eq!(
        gives(&format!("permit ({team}, {read}, {doc});")),
        Some(vec![crate::Gift {
            action: "iam:document.read".to_owned(),
            on: named("Iam::Document", DOC),
            within: false,
        }]),
    );
    // On the entity and on everything in it are two things, but for one
    // that holds nothing.
    let within = |of: &str| {
        gives(&format!("permit ({team}, {read}, resource in {of});"))
            .map(|given| given.iter().map(|gift| gift.within).collect::<Vec<_>>())
    };
    assert_eq!(
        within(&format!("Iam::Document::\"{DOC}\"")),
        Some(vec![true])
    );
    assert_eq!(within(&format!("Iam::Org::\"{ORG}\"")), Some(vec![true]));
    // The organization's members bear the organization's own id.
    assert_eq!(
        within(&format!("Iam::OrgMembers::\"{ORG}\"")),
        Some(vec![true])
    );
    assert_eq!(
        within("Iam::Bot::\"grn:acme/iam/bot/b\""),
        Some(vec![false])
    );
    for untold in [
        format!("permit ({team}, action, {doc});"),
        format!("permit ({team}, {read}, resource is Iam::Document in Iam::Org::\"{ORG}\");"),
        format!("permit ({team}, {read}, {doc}) when {{ context.via == \"web\" }};"),
        format!("permit ({team}, {read}, {doc}) unless {{ true }};"),
    ] {
        assert_eq!(gives(&untold), None, "{untold}");
    }
}
