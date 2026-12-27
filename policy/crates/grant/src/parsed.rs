//! What a stored guardrail or permit parsed to, kept so a read does not
//! parse it again (ADR-0463). Parsing is most of what a decision costs,
//! and every decision composes all of an organization's policies.
//!
//! No read is kept: each request reads which policies are active, and
//! their bodies, from the database, and an entry answers only for a row
//! holding the same organization, GRN and whole body as the one it was
//! parsed from.

use std::collections::HashMap;
use std::sync::{Mutex, MutexGuard, PoisonError};

use decision::OrgGrn;

use crate::body::{Body, Stored, StoredPolicy};
use crate::error::Error;

/// The most bytes of text the parsed policies are kept for. Past it all
/// are dropped and parsed again.
const HELD_TEXT: usize = 2 * 1024 * 1024;

/// The policies already parsed.
#[derive(Debug, Default)]
pub(crate) struct Parsed(Mutex<Held>);

#[derive(Debug, Default)]
struct Held {
    by_policy: HashMap<(String, String), (Stored, StoredPolicy)>,
    bytes: usize,
}

impl Parsed {
    /// What [`Body::into_policy`] answers for `body` as `org`'s `grn`.
    pub(crate) fn policy(
        &self,
        org: &OrgGrn,
        grn: &str,
        body: Stored,
    ) -> Result<StoredPolicy, Error> {
        // A role link holds no text to parse.
        if matches!(body, Stored::RoleLink { .. }) {
            return Body(body).into_policy(grn);
        }
        let key = (org.as_str().to_owned(), grn.to_owned());
        if let Some((from, policy)) = self.held().by_policy.get(&key)
            && *from == body
        {
            return Ok(policy.clone());
        }
        // Parsed with the lock open: two readers of one new body parse
        // it twice and keep one.
        let policy = Body(body.clone()).into_policy(grn)?;
        let size = text(&body);
        let mut held = self.held();
        if held.bytes + size > HELD_TEXT {
            *held = Held::default();
        }
        held.bytes += size;
        if let Some((replaced, _)) = held.by_policy.insert(key, (body, policy.clone())) {
            held.bytes -= text(&replaced);
        }
        Ok(policy)
    }

    /// The map, also after a holder panicked: nothing is kept half
    /// written.
    fn held(&self) -> MutexGuard<'_, Held> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

/// The bytes of text a body holds.
fn text(body: &Stored) -> usize {
    match body {
        Stored::RoleLink { .. } => 0,
        Stored::Guardrail { source } | Stored::Permit { source, .. } => source.len(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const GRN: &str = "grn:root/iam/policy/p";

    fn org(name: &str) -> OrgGrn {
        OrgGrn::named(name)
    }

    fn source(action: &str) -> String {
        format!(r#"forbid(principal, action == Iam::Action::"{action}", resource);"#)
    }

    fn guardrail(action: &str) -> Stored {
        Stored::Guardrail {
            source: source(action),
        }
    }

    fn written(parsed: Result<StoredPolicy, Error>) -> String {
        match parsed.expect("the body parses") {
            StoredPolicy::Guardrail(policy) | StoredPolicy::Permit(policy) => {
                format!("{} {policy}", policy.id())
            }
            StoredPolicy::Link(link) => format!("{link:?}"),
        }
    }

    #[test]
    fn a_kept_body_answers_as_a_fresh_parse_does() {
        let parsed = Parsed::default();
        let fresh = written(Body(guardrail("org.invite")).into_policy(GRN));
        for _ in 0..2 {
            let kept = parsed.policy(&org("a"), GRN, guardrail("org.invite"));
            assert_eq!(written(kept), fresh);
        }
    }

    #[test]
    fn another_body_under_the_same_grn_is_parsed_again() {
        let parsed = Parsed::default();
        written(parsed.policy(&org("a"), GRN, guardrail("org.invite")));
        let changed = written(parsed.policy(&org("a"), GRN, guardrail("org.rename")));
        assert!(changed.contains("org.rename"), "{changed}");

        // The same text as a permit is refused, not answered as the
        // guardrail it was.
        let permit = Stored::Permit {
            source: source("org.rename"),
            org: org("a").as_str().to_owned(),
            writer: "platform".to_owned(),
        };
        assert!(matches!(
            parsed.policy(&org("a"), GRN, permit),
            Err(Error::PermitForbids)
        ));
    }

    #[test]
    fn two_organizations_keep_their_own() {
        let parsed = Parsed::default();
        written(parsed.policy(&org("a"), GRN, guardrail("org.invite")));
        written(parsed.policy(&org("b"), GRN, guardrail("org.invite")));
        assert_eq!(parsed.held().by_policy.len(), 2);
    }

    #[test]
    fn what_is_kept_is_bounded_by_its_text() {
        let parsed = Parsed::default();
        let each = source("org.invite").len();
        for number in 0..=(HELD_TEXT / each) {
            let grn = format!("{GRN}{number}");
            written(parsed.policy(&org("a"), &grn, guardrail("org.invite")));
        }
        let held = parsed.held();
        assert_eq!((held.by_policy.len(), held.bytes), (1, each));
    }
}
