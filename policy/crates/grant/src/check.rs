//! What a write of a permit or a guardrail would say of it, without
//! storing it, and the policy as choices (ADR-0427).

use cedar_policy::{ParseErrors, Policy, PolicyId};
use cedar_policy_formatter::{Config, policies_str_to_pretty};
use decision::{Engine, OrgGrn};
use miette::Diagnostic;

use crate::body::{Body, BodyKind, StoredPolicy};
use crate::choices::{self, Choices};
use crate::error::Error;
use crate::permit_right::PermitRight;

/// Whose checks a policy is checked with.
#[derive(Debug, Clone, Copy)]
pub enum Checked<'a> {
    /// A `forbid` of the organization.
    Guardrail(&'a OrgGrn),
    /// A `permit` of the organization the right was given on.
    Permit(&'a PermitRight),
}

/// What is checked.
#[derive(Debug, Clone, Copy)]
pub enum Draft<'a> {
    /// A policy's text.
    Text(&'a str),
    /// A policy's choices.
    Choices(&'a Choices),
}

/// Why a write would refuse the policy, and where in its text.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Problem {
    /// The write's own words.
    pub message: String,
    /// The line and column the fault starts at, each from 1.
    pub at: Option<(u32, u32)>,
}

/// What a check answers: problems, or else the policy.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Report {
    /// Why a write would refuse it. With any, the rest is empty.
    pub problems: Vec<Problem>,
    /// The policy as choices, where its text says exactly that.
    pub choices: Option<Choices>,
    /// The text laid out, or written from the choices.
    pub text: String,
}

/// Checks a draft with the checks its write makes, through the function
/// that builds what the write stores.
pub fn check(engine: &Engine, checked: Checked<'_>, draft: Draft<'_>) -> Result<Report, Error> {
    match draft {
        Draft::Text(source) => check_text(engine, checked, source),
        Draft::Choices(wanted) => check_choices(engine, checked, wanted),
    }
}

fn org_and_kind(checked: Checked<'_>) -> (&OrgGrn, BodyKind) {
    match checked {
        Checked::Guardrail(org) => (org, BodyKind::Guardrail),
        Checked::Permit(right) => (right.org(), BodyKind::Permit),
    }
}

fn build(engine: &Engine, checked: Checked<'_>, source: &str) -> Result<Body, Error> {
    match checked {
        Checked::Guardrail(org) => Body::guardrail(engine, org, source),
        Checked::Permit(right) => Body::permit(engine, right, source),
    }
}

/// The policy a write of `source` would store under `grn`, for a trial
/// to decide with (ADR-0430). It refuses what a write refuses.
pub fn compiled(
    engine: &Engine,
    checked: Checked<'_>,
    source: &str,
    grn: &str,
) -> Result<Policy, Error> {
    match build(engine, checked, source)?.into_policy(grn)? {
        StoredPolicy::Guardrail(policy) | StoredPolicy::Permit(policy) => Ok(policy),
        StoredPolicy::Link(link) => Err(Error::StoredBody {
            policy: link.id.to_string(),
            source: "a text built a role link".into(),
        }),
    }
}

/// Parses a text [`build`] took.
fn parsed(source: &str) -> Result<Policy, Error> {
    Policy::parse(Some(PolicyId::new("candidate")), source)
        .map_err(|error| Error::PermitSyntax(error.into()))
}

/// The text laid out, where the layout is one a write takes too.
fn laid_out(engine: &Engine, checked: Checked<'_>, source: &str) -> String {
    match policies_str_to_pretty(source, &Config::default()) {
        Ok(pretty) if build(engine, checked, pretty.trim_end()).is_ok() => {
            pretty.trim_end().to_owned()
        }
        _ => source.to_owned(),
    }
}

fn check_text(engine: &Engine, checked: Checked<'_>, source: &str) -> Result<Report, Error> {
    if let Err(error) = build(engine, checked, source) {
        return Ok(Report {
            problems: problems_of(engine, source, error)?,
            ..Report::default()
        });
    }
    let (org, kind) = org_and_kind(checked);
    let policy = parsed(source)?;
    Ok(Report {
        problems: Vec::new(),
        choices: choices::read(engine, org, kind, source, &policy),
        text: laid_out(engine, checked, source),
    })
}

fn check_choices(engine: &Engine, checked: Checked<'_>, wanted: &Choices) -> Result<Report, Error> {
    let refused = |message: String| Report {
        problems: vec![Problem { message, at: None }],
        ..Report::default()
    };
    let (org, kind) = org_and_kind(checked);
    let written = match choices::write(engine, org, kind, wanted) {
        Ok(written) => written,
        Err(message) => return Ok(refused(message)),
    };
    if let Err(error) = build(engine, checked, &written) {
        let problems = problems_of(engine, &written, error)?;
        // The places are those of a text the caller was not given.
        return Ok(Report {
            problems: problems
                .into_iter()
                .map(|problem| Problem {
                    at: None,
                    ..problem
                })
                .collect(),
            ..Report::default()
        });
    }
    let text = laid_out(engine, checked, &written);
    let read = choices::read(engine, org, kind, &text, &parsed(&text)?);
    if read.as_ref() != Some(wanted) {
        return Ok(refused(
            "these choices cannot be written as one policy".to_owned(),
        ));
    }
    Ok(Report {
        problems: Vec::new(),
        choices: read,
        text,
    })
}

/// A write's refusal of `source` as problems. A failure that is not the
/// text's is the check's own.
fn problems_of(engine: &Engine, source: &str, error: Error) -> Result<Vec<Problem>, Error> {
    let message = error.to_string();
    let at = match &error {
        Error::DividedName { at, .. } => *at,
        Error::GuardrailSyntax(cause) | Error::PermitSyntax(cause) => cause
            .downcast_ref::<ParseErrors>()
            .and_then(|errors| place(source, errors)),
        Error::Refused(decision::Error::Validation(_)) => {
            let faults = engine.faults(&parsed(source)?).map_err(Error::Refused)?;
            if !faults.is_empty() {
                return Ok(faults
                    .iter()
                    .map(|fault| Problem {
                        message: decision::Error::Validation(fault.to_string()).to_string(),
                        at: place(source, fault),
                    })
                    .collect());
            }
            None
        }
        Error::GuardrailPermits
        | Error::GuardrailTooDeep
        | Error::PermitForbids
        | Error::PermitTooDeep
        | Error::PermitResourceUnscoped
        | Error::PermitResourceByType(_)
        | Error::ForeignEntity(_)
        | Error::Refused(_) => None,
        _ => return Err(error),
    };
    Ok(vec![Problem { message, at }])
}

/// The line and column of a diagnostic's first label.
fn place(source: &str, diagnostic: &dyn Diagnostic) -> Option<(u32, u32)> {
    let offset = diagnostic.labels()?.next()?.offset();
    let before = source.get(..offset)?;
    let line = before.matches('\n').count() + 1;
    let column = before.rsplit('\n').next()?.chars().count() + 1;
    Some((u32::try_from(line).ok()?, u32::try_from(column).ok()?))
}

#[cfg(test)]
mod tests;
