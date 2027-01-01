//! ADR-0473 decision 18: in a version stored from now the name of a
//! divided action is a group of its parts, so a comparison of the
//! action to one is stored as `in`. Only those tokens of the text are
//! rewritten. A version stored before keeps its text, and is asked by
//! the action its operation asked then.

use std::borrow::Cow;
use std::ops::Range;

use cedar_policy::{ActionConstraint, Policy};

/// The actions that are groups of the parts they were divided into.
const DIVIDED: [&str; 3] = ["org.update", "org.invite", "policy.attach"];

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
            at += rest.find('\n').unwrap_or(rest.len());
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

/// An entity literal starting at `at`: the token after it, and whether
/// it names a divided action.
fn literal(tokens: &[Token<'_>], at: usize) -> Option<(usize, bool)> {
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
    Some((next + 1, is_divided(&written)))
}

/// Read as Cedar reads a scope, so an escape in the id names what it
/// spells.
fn is_divided(written: &str) -> bool {
    let probe = format!("permit (principal, action == {written}, resource);");
    Policy::parse(None, probe).is_ok_and(|policy| match policy.action_constraint() {
        ActionConstraint::Eq(action) => {
            action.type_name().to_string() == "Iam::Action"
                && DIVIDED.contains(&action.id().unescaped())
        }
        ActionConstraint::Any | ActionConstraint::In(_) => false,
    })
}

/// `action == X`, `X == action` and their `!=`, where `X` is divided.
fn comparison(source: &str, tokens: &[Token<'_>], at: usize) -> Option<(Range<usize>, String)> {
    let operator = |at: usize| ["==", "!="].into_iter().find(|two| is(tokens, at, two));
    let (operator, named, last) = if is_action(tokens, at) {
        let operator = operator(at + 1)?;
        let (after, divided) = literal(tokens, at + 2)?;
        if !divided {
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
        let (after, divided) = literal(tokens, at)?;
        let operator = operator(after)?;
        if !divided || !is_action(tokens, after + 1) {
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

/// `[X, ...].contains(action)`, where a member is divided.
fn contains(source: &str, tokens: &[Token<'_>], at: usize) -> Option<(Range<usize>, String)> {
    if !is(tokens, at, "[") {
        return None;
    }
    let mut next = at + 1;
    let mut any = false;
    while !is(tokens, next, "]") {
        let (after, divided) = literal(tokens, next)?;
        any |= divided;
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
