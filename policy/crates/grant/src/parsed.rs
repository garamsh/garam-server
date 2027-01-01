//! What a stored guardrail or permit parsed to, kept so a read does not
//! parse it again (ADR-0463). Parsing is most of what a decision costs,
//! and every decision composes all of an organization's policies.
//!
//! No read is kept: each request reads which policies are active, and
//! their bodies, from the database, and an entry answers only for a row
//! holding the same organization, GRN and whole body as the one it was
//! parsed from.
//!
//! It is bounded by what the parses are estimated to hold, not by their
//! text: short text can parse to a large tree.

use std::collections::{HashMap, HashSet};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use decision::OrgGrn;

use crate::body::{Body, Stored, StoredPolicy};
use crate::error::Error;

/// The most the kept parses may hold, by [`cost`].
const KEPT: usize = 64 * 1024 * 1024;

/// What a token and a byte of a body are counted as. A parse is a tree
/// of about one node a token, and it keeps its text. Both are set above
/// what was measured (ADR-0463): the worst shape, `1+1+…`, held 144
/// bytes for each byte of it.
const PER_TOKEN: usize = 150;
const PER_BYTE: usize = 16;

/// The policies already parsed, an organization's kept and dropped
/// together.
#[derive(Debug, Default)]
pub(crate) struct Parsed(Mutex<Held>, Mutex<HashSet<String>>);

#[derive(Debug, Default)]
struct Held {
    by_org: HashMap<String, Kept>,
    cost: usize,
    reads: u64,
}

/// One organization's parses, by GRN, as its latest read found them.
#[derive(Debug)]
struct Kept {
    by_grn: Arc<ByGrn>,
    cost: usize,
    /// [`Held::reads`] at that read.
    read: u64,
}

type ByGrn = HashMap<String, Arc<(Stored, StoredPolicy)>>;

impl Parsed {
    /// Logs, once for each policy, that a version stored before cannot
    /// be read as one stored since.
    pub(crate) fn tell_unread(&self, grn: &str) {
        let mut told = self.1.lock().unwrap_or_else(PoisonError::into_inner);
        if told.insert(grn.to_owned()) {
            tracing::warn!(
                policy = grn,
                "a version stored before the actions were divided names a part and an old name \
                 outside `action in`: it is asked both ways"
            );
        }
    }

    /// What [`Body::into_policy`] answers for each of `rows`, `org`'s
    /// active policies by GRN, in their order. An organization whose
    /// rows cost more than [`KEPT`] is not kept, and past the bound the
    /// organizations longest unread are dropped.
    pub(crate) fn policies(
        &self,
        org: &OrgGrn,
        rows: Vec<(String, Stored)>,
    ) -> Result<Vec<StoredPolicy>, Error> {
        let total: usize = rows.iter().map(|(_, body)| cost(body)).sum();
        let keep = total <= KEPT;
        let before = self
            .held()
            .by_org
            .get(org.as_str())
            .map(|kept| Arc::clone(&kept.by_grn));
        // Parsed with the lock open: two readers of one new body parse
        // it twice and keep one.
        let mut after = ByGrn::new();
        let mut policies = Vec::with_capacity(rows.len());
        for (grn, body) in rows {
            // A role link holds no text to parse.
            if matches!(body, Stored::RoleLink { .. }) {
                policies.push(Body(body).into_policy(&grn)?);
                continue;
            }
            let held = before
                .as_ref()
                .and_then(|by_grn| by_grn.get(&grn))
                .filter(|entry| entry.0 == body);
            let entry = match held {
                Some(entry) => Arc::clone(entry),
                None => {
                    let policy = Body(body.clone()).into_policy(&grn)?;
                    Arc::new((body, policy))
                }
            };
            policies.push(entry.1.clone());
            if keep {
                after.insert(grn, entry);
            }
        }
        self.keep(org, after, total);
        Ok(policies)
    }

    /// Replaces what is kept of `org` with `by_grn`, nothing where it is
    /// empty.
    fn keep(&self, org: &OrgGrn, by_grn: ByGrn, cost: usize) {
        let mut held = self.held();
        if let Some(replaced) = held.by_org.remove(org.as_str()) {
            held.cost -= replaced.cost;
        }
        if by_grn.is_empty() {
            return;
        }
        held.reads += 1;
        let read = held.reads;
        held.cost += cost;
        let by_grn = Arc::new(by_grn);
        held.by_org
            .insert(org.as_str().to_owned(), Kept { by_grn, cost, read });
        // The one just kept is the latest read and within the bound, so
        // it is never dropped here.
        while held.cost > KEPT {
            let Some(oldest) = held
                .by_org
                .iter()
                .min_by_key(|(_, kept)| kept.read)
                .map(|(org, _)| org.clone())
            else {
                break;
            };
            if let Some(dropped) = held.by_org.remove(&oldest) {
                held.cost -= dropped.cost;
            }
        }
    }

    /// The map, also after a holder panicked: nothing is kept half
    /// written.
    fn held(&self) -> MutexGuard<'_, Held> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

/// An estimate, from above, of the memory a body and its parse hold.
fn cost(body: &Stored) -> usize {
    let source = match body {
        Stored::RoleLink { .. } => return 0,
        Stored::Guardrail { source } | Stored::Permit { source, .. } => source,
    };
    // A run of a name's characters is one token, and every other
    // character but a space is its own.
    let mut in_name = false;
    let tokens = source
        .chars()
        .filter(|&c| {
            let name = c.is_alphanumeric() || c == '_';
            let starts = !c.is_whitespace() && !(name && in_name);
            in_name = name;
            starts
        })
        .count();
    tokens * PER_TOKEN + source.len() * PER_BYTE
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

    /// The longest guardrail of the shape that parses to the most.
    fn large() -> Stored {
        let head = r#"forbid(principal, action == Iam::Action::"org.invite", resource)"#;
        Stored::Guardrail {
            source: format!("{head} when {{ {}1 == 1 }};", "1+".repeat(2000)),
        }
    }

    fn written(policy: &StoredPolicy) -> String {
        match policy {
            StoredPolicy::Guardrail(policy) | StoredPolicy::Permit(policy) => {
                format!("{} {policy}", policy.id())
            }
            StoredPolicy::Link(link) => format!("{link:?}"),
        }
    }

    fn read(parsed: &Parsed, name: &str, body: Stored) -> String {
        let policies = parsed
            .policies(&org(name), vec![(GRN.to_owned(), body)])
            .expect("the body parses");
        written(&policies[0])
    }

    /// `count` copies of [`large`], as many organizations' policies.
    fn read_large(parsed: &Parsed, name: &str, count: usize) {
        let rows = (0..count)
            .map(|number| (format!("{GRN}{number}"), large()))
            .collect();
        parsed.policies(&org(name), rows).expect("the bodies parse");
    }

    fn kept(parsed: &Parsed) -> Vec<String> {
        let mut orgs: Vec<String> = parsed.held().by_org.keys().cloned().collect();
        orgs.sort();
        orgs
    }

    fn names(names: &[&str]) -> Vec<String> {
        names
            .iter()
            .map(|name| org(name).as_str().to_owned())
            .collect()
    }

    #[test]
    fn a_kept_body_answers_as_a_fresh_parse_does() {
        let parsed = Parsed::default();
        let fresh = written(&Body(guardrail("org.invite")).into_policy(GRN).unwrap());
        for _ in 0..2 {
            assert_eq!(read(&parsed, "a", guardrail("org.invite")), fresh);
        }
    }

    #[test]
    fn another_body_under_the_same_grn_is_parsed_again() {
        let parsed = Parsed::default();
        read(&parsed, "a", guardrail("org.invite"));
        let changed = read(&parsed, "a", guardrail("org.rename"));
        assert!(changed.contains("org.rename"), "{changed}");

        // The same text as a permit is refused, not answered as the
        // guardrail it was.
        let permit = Stored::Permit {
            source: source("org.rename"),
            org: org("a").as_str().to_owned(),
            writer: "platform".to_owned(),
        };
        assert!(matches!(
            parsed.policies(&org("a"), vec![(GRN.to_owned(), permit)]),
            Err(Error::PermitForbids)
        ));
    }

    #[test]
    fn two_organizations_keep_their_own() {
        let parsed = Parsed::default();
        for _ in 0..2 {
            let a = read(&parsed, "a", guardrail("org.invite"));
            let b = read(&parsed, "b", guardrail("org.rename"));
            assert!(a.contains("org.invite"), "{a}");
            assert!(b.contains("org.rename"), "{b}");
        }
        assert_eq!(kept(&parsed), names(&["a", "b"]));
    }

    #[test]
    fn a_body_is_counted_as_what_it_parses_to() {
        // What the worst shape was measured to hold for each byte.
        let Stored::Guardrail { source } = large() else {
            unreachable!()
        };
        assert!(cost(&large()) >= 144 * source.len());
    }

    #[test]
    fn what_a_read_no_longer_holds_is_dropped() {
        let parsed = Parsed::default();
        read_large(&parsed, "a", 3);
        let three = parsed.held().cost;
        read_large(&parsed, "a", 1);
        assert_eq!(parsed.held().cost * 3, three);
        parsed.policies(&org("a"), Vec::new()).unwrap();
        assert_eq!((kept(&parsed), parsed.held().cost), (Vec::new(), 0));
    }

    #[test]
    fn an_organization_past_the_bound_is_not_kept_and_drops_no_other() {
        let parsed = Parsed::default();
        read(&parsed, "a", guardrail("org.invite"));
        // Under 2 MiB of text, and far past the bound once parsed.
        read_large(&parsed, "b", KEPT / cost(&large()) + 1);
        assert_eq!(kept(&parsed), names(&["a"]));
    }

    #[test]
    fn past_the_bound_the_organization_longest_unread_is_dropped() {
        let parsed = Parsed::default();
        // Three of these fit and four do not.
        let each = KEPT / cost(&large()) / 3;
        for name in ["a", "b", "c", "a", "d"] {
            read_large(&parsed, name, each);
        }
        assert_eq!(kept(&parsed), names(&["a", "c", "d"]));
        assert!(parsed.held().cost <= KEPT);
    }
}
