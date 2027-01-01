//! ADR-0473 decision 18: in a version stored from now the name of a
//! divided action is a group of its parts, so a comparison of the
//! action to one is stored as `in`. Only those tokens of the text are
//! rewritten. A version stored before keeps its text, and is asked by
//! the action its operation asked then.

//!
//! A rewrite reads the shapes it knows and no other. What says whether
//! a text may be stored is its tree: a divided action's name stands
//! only where `action in` reads it as its parts.

use std::borrow::Cow;
use std::ops::Range;

use cedar_policy::{ActionConstraint, Policy, PolicyId};
use serde_json::{Value, json};

use crate::choices::TREE_STACK;

/// The actions that are groups of the parts they were divided into.
const DIVIDED: [&str; 3] = ["org.update", "org.invite", "policy.attach"];

/// The parts they were divided into.
const PARTS: [&str; 11] = [
    "org.edit",
    "connection.manage",
    "trust-policy.manage",
    "plugin.manage",
    "org.invitation-manage",
    "org.member-role",
    "org.member-suspend",
    "org.member-remove",
    "policy.link",
    "group.grant",
    "project.grant",
];

/// What an entity literal names, as the rewrite tells them apart.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Name {
    /// An action that was divided.
    Divided,
    /// A group of actions the schema declares, which equals no action
    /// asked and holds many under `in`.
    Group,
    Other,
}

/// `source` with every `==`, `!=` and set's `contains` that compares
/// the action to a divided one asking whether the action is in it.
pub(crate) fn grouped(source: &str) -> Cow<'_, str> {
    let tokens = tokens(source);
    let mut edits: Vec<(Range<usize>, String)> = Vec::new();
    for at in 0..tokens.len() {
        if let Some(edit) =
            comparison(source, &tokens, at).or_else(|| contains(source, &tokens, at))
        {
            edits.push(edit);
        }
    }
    if edits.is_empty() {
        return Cow::Borrowed(source);
    }
    let mut rewritten = source.to_owned();
    for (span, text) in edits.into_iter().rev() {
        rewritten.replace_range(span, &text);
    }
    Cow::Owned(rewritten)
}

struct Token<'a> {
    text: &'a str,
    at: usize,
}

impl Token<'_> {
    fn end(&self) -> usize {
        self.at + self.text.len()
    }
}

/// The text's words, strings and punctuation, without its comments.
fn tokens(source: &str) -> Vec<Token<'_>> {
    let bytes = source.as_bytes();
    let word = |byte: u8| byte.is_ascii_alphanumeric() || byte == b'_';
    let mut tokens = Vec::new();
    let mut at = 0;
    while at < bytes.len() {
        let rest = &source[at..];
        let length = if rest.starts_with("//") {
            // Cedar ends a comment at either.
            at += rest.find(['\n', '\r']).unwrap_or(rest.len());
            continue;
        } else if bytes[at] == b'"' {
            let mut end = at + 1;
            while end < bytes.len() && bytes[end] != b'"' {
                end += if bytes[end] == b'\\' { 2 } else { 1 };
            }
            (end + 1).min(bytes.len()) - at
        } else if word(bytes[at]) {
            rest.bytes().take_while(|byte| word(*byte)).count()
        } else if ["::", "==", "!="].iter().any(|two| rest.starts_with(two)) {
            2
        } else {
            rest.chars().next().map_or(1, char::len_utf8)
        };
        let text = &source[at..at + length];
        if !text.trim().is_empty() {
            tokens.push(Token { text, at });
        }
        at += length;
    }
    tokens
}

fn is(tokens: &[Token<'_>], at: usize, text: &str) -> bool {
    tokens.get(at).is_some_and(|token| token.text == text)
}

/// The variable `action` at `at`, and not an attribute of that name.
fn is_action(tokens: &[Token<'_>], at: usize) -> bool {
    is(tokens, at, "action")
        && !(at > 0 && is(tokens, at - 1, "."))
        && !is(tokens, at + 1, ".")
        && !is(tokens, at + 1, "::")
}

/// An entity literal starting at `at`: the token after it, and what
/// it names.
fn literal(tokens: &[Token<'_>], at: usize) -> Option<(usize, Name)> {
    let mut next = at;
    let mut written = String::new();
    loop {
        let name = tokens.get(next)?.text;
        written.push_str(name);
        if name.starts_with('"') {
            break;
        }
        if !is(tokens, next + 1, "::") {
            return None;
        }
        written.push_str("::");
        next += 2;
    }
    if next == at {
        return None;
    }
    Some((next + 1, named(&written)))
}

/// Read as Cedar reads a scope, so an escape in the id names what it
/// spells.
fn named(written: &str) -> Name {
    let probe = format!("permit (principal, action == {written}, resource);");
    let Ok(policy) = Policy::parse(None, probe) else {
        return Name::Other;
    };
    let ActionConstraint::Eq(action) = policy.action_constraint() else {
        return Name::Other;
    };
    let id = action.id().unescaped();
    if action.type_name().to_string() == "Iam::Action" && DIVIDED.contains(&id) {
        Name::Divided
    } else if id.ends_with(".*") || id.starts_with("role-") {
        Name::Group
    } else {
        Name::Other
    }
}

/// `action == X`, `X == action` and their `!=`, where `X` is divided.
fn comparison(source: &str, tokens: &[Token<'_>], at: usize) -> Option<(Range<usize>, String)> {
    let operator = |at: usize| ["==", "!="].into_iter().find(|two| is(tokens, at, two));
    let (operator, named, last) = if is_action(tokens, at) {
        let operator = operator(at + 1)?;
        let (after, name) = literal(tokens, at + 2)?;
        if name != Name::Divided {
            return None;
        }
        // The `in` of one replaces the operator and nothing else.
        if operator == "==" {
            let two = &tokens[at + 1];
            return Some((two.at..two.end(), "in".to_owned()));
        }
        (operator, at + 2..after, after - 1)
    } else {
        // A literal is read from its first name, not from inside one.
        if at > 0 && is(tokens, at - 1, "::") {
            return None;
        }
        let (after, name) = literal(tokens, at)?;
        let operator = operator(after)?;
        if name != Name::Divided || !is_action(tokens, after + 1) {
            return None;
        }
        (operator, at..after, after + 1)
    };
    let named = &source[tokens[named.start].at..tokens[named.end - 1].end()];
    let asked = if operator == "==" {
        format!("action in {named}")
    } else {
        format!("!(action in {named})")
    };
    Some((tokens[at].at..tokens[last].end(), asked))
}

/// `[X, ...].contains(action)`, where a member is divided and none is a
/// group, which `in` would open where `contains` did not.
fn contains(source: &str, tokens: &[Token<'_>], at: usize) -> Option<(Range<usize>, String)> {
    if !is(tokens, at, "[") {
        return None;
    }
    let mut next = at + 1;
    let mut any = false;
    while !is(tokens, next, "]") {
        let (after, name) = literal(tokens, next)?;
        if name == Name::Group {
            return None;
        }
        any |= name == Name::Divided;
        next = if is(tokens, after, ",") {
            after + 1
        } else {
            after
        };
    }
    let call = [".", "contains", "("]
        .iter()
        .enumerate()
        .all(|(n, text)| is(tokens, next + 1 + n, text));
    if !any || !call || !is_action(tokens, next + 4) || !is(tokens, next + 5, ")") {
        return None;
    }
    // Parenthesized, since a `!` before the set binds tighter than
    // `in`.
    let set = &source[tokens[at].at..tokens[next].end()];
    Some((
        tokens[at].at..tokens[next + 5].end(),
        format!("(action in {set})"),
    ))
}

/// A divided action named where the text does not ask whether the
/// action is in it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Misplaced {
    pub(crate) name: String,
    /// The line and column it is written at in `source`, each from 1.
    pub(crate) at: Option<(u32, u32)>,
}

/// The first divided action `stored`, the rewrite of `source`, names
/// outside an `action in`. A tree that cannot be read is not taken to
/// name none.
pub(crate) fn misplaced(source: &str, stored: &str) -> Option<Misplaced> {
    let Some(found) = with_tree(stored, |tree| named_outside(tree, &DIVIDED)) else {
        return Some(Misplaced {
            name: String::new(),
            at: None,
        });
    };
    let name = found.into_iter().next()?;
    Some(Misplaced {
        at: place(source, stored),
        name,
    })
}

/// What `read` makes of the tree Cedar reads `source` as, on a stack
/// that holds it: the tree is as deep as the text nests, so it is read
/// and dropped there too.
fn with_tree<T: Send>(source: &str, read: impl FnOnce(&Value) -> T + Send) -> Option<T> {
    let policy = Policy::parse(Some(PolicyId::new("read")), source).ok()?;
    std::thread::scope(|threads| {
        std::thread::Builder::new()
            .stack_size(TREE_STACK)
            .spawn_scoped(threads, || Some(read(&policy.to_json().ok()?)))
            .ok()?
            .join()
            .ok()?
    })
}

/// The id of `uid` where it is one of the actions `among`.
fn action_of(uid: &Value, among: &[&str]) -> Option<String> {
    let id = uid["id"].as_str()?;
    (uid["type"] == "Iam::Action" && among.contains(&id)).then(|| id.to_owned())
}

/// Collects the actions `among` that `node` names other than as what
/// the action is asked to be in.
fn walk(node: &Value, among: &[&str], found: &mut Vec<String>) {
    let literal = |node: &Value| node["Value"].get("__entity").is_some();
    if let Some(uid) = node.get("__entity") {
        found.extend(action_of(uid, among));
        return;
    }
    if node["in"]["left"] == json!({ "Var": "action" }) {
        let right = &node["in"]["right"];
        if let Some(members) = right["Set"].as_array() {
            members
                .iter()
                .filter(|member| !literal(member))
                .for_each(|member| walk(member, among, found));
        } else if !literal(right) {
            walk(right, among, found);
        }
        return;
    }
    match node {
        Value::Object(fields) => fields.values().for_each(|field| walk(field, among, found)),
        Value::Array(items) => items.iter().for_each(|item| walk(item, among, found)),
        _ => {}
    }
}

/// The actions `among` that `tree` names outside an `action in`.
fn named_outside(tree: &Value, among: &[&str]) -> Vec<String> {
    let mut found = Vec::new();
    let scope = &tree["action"];
    if scope["op"] != "in" {
        found.extend(action_of(&scope["entity"], among));
    }
    walk(&tree["conditions"], among, &mut found);
    found
}

/// Where in `source` the first divided action outside an `action in` is
/// written. Each is renamed in turn in the stored text, whose literals
/// are `source`'s in their order, and the tree says which stayed out.
fn place(source: &str, stored: &str) -> Option<(u32, u32)> {
    let names = |text: &str| -> Vec<(usize, usize)> {
        let tokens = tokens(text);
        (0..tokens.len())
            .filter_map(|at| {
                if at > 0 && is(&tokens, at - 1, "::") {
                    return None;
                }
                let (after, name) = literal(&tokens, at)?;
                let id = &tokens[after - 1];
                (name == Name::Divided).then_some((id.at, id.text.len()))
            })
            .collect()
    };
    let written = names(stored);
    let mut marked = stored.to_owned();
    for (n, (at, length)) in written.iter().enumerate().rev() {
        marked.replace_range(*at..at + length, &format!("\"divided-{n}\""));
    }
    let marks: Vec<String> = (0..written.len()).map(|n| format!("divided-{n}")).collect();
    let marks: Vec<&str> = marks.iter().map(String::as_str).collect();
    let n = with_tree(&marked, |tree| named_outside(tree, &marks))?
        .iter()
        .filter_map(|id| marks.iter().position(|mark| mark == id))
        .min()?;
    let (at, _) = *names(source).get(n)?;
    let before = source.get(..at)?;
    let line = before.matches('\n').count() + 1;
    let column = before.rsplit('\n').next()?.chars().count() + 1;
    Some((u32::try_from(line).ok()?, u32::try_from(column).ok()?))
}

/// Whether `source` names a part of a divided action.
pub(crate) fn names_a_part(source: &str) -> bool {
    // Spelled with an escape, a name holds no part's text.
    if !source.contains("\\u") && !PARTS.iter().any(|part| source.contains(part)) {
        return false;
    }
    fn any(node: &Value) -> bool {
        if ["__entity", "entity"]
            .iter()
            .any(|key| action_of(&node[*key], &PARTS).is_some())
        {
            return true;
        }
        match node {
            Value::Object(fields) => fields.values().any(any),
            Value::Array(items) => items.iter().any(any),
            _ => false,
        }
    }
    // The scope's list holds bare references.
    with_tree(source, |tree| {
        any(tree)
            || tree["action"]["entities"]
                .as_array()
                .is_some_and(|listed| listed.iter().any(|uid| action_of(uid, &PARTS).is_some()))
    })
    .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::grouped;

    const UPDATE: &str = r#"Iam::Action::"org.update""#;

    #[test]
    fn only_the_comparisons_of_the_action_to_a_divided_one_are_rewritten() {
        for (given, stored) in [
            ("action == X", "action in X"),
            ("action != X", "!(action in X)"),
            ("X == action", "action in X"),
            ("X != action", "!(action in X)"),
            ("![X].contains(action)", "!(action in [X])"),
        ] {
            let written = |scope: &str, condition: &str| {
                let text = format!(
                    r#"@id("(x)") forbid (principal, {scope}, resource) when {{ {condition} }};"#
                );
                text.replace('X', UPDATE)
            };
            // The comment is the writer's, and stays as written.
            let note = format!(" // action == {UPDATE}");
            assert_eq!(
                grouped(&(written("action == X", given) + &note)),
                written("action in X", stored) + &note
            );
        }
        // Spelled another way, it is the same action.
        let spelled = r#"action == Iam :: Action :: "org\u{2e}update""#;
        assert_eq!(grouped(spelled), spelled.replace("==", "in"));
        for kept in [
            r#"action == Iam::Action::"org.read""#,
            r#"action in [Iam::Action::"org.update"]"#,
            r#"context.action == Iam::Action::"org.update""#,
            r#"resource.note == "action == Iam::Action::\"org.update\"""#,
            r#"resource == Iam::Org::"org.update""#,
        ] {
            assert_eq!(grouped(kept), kept);
        }
    }
}
