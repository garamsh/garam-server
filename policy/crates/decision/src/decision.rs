use cedar_policy::{AuthorizationError, Decision as CedarDecision, PolicyId, Response};

/// The answer to one evaluation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Outcome {
    /// The subject may perform the action.
    Allow,
    /// The subject may not.
    Deny,
}

/// One ground of a decision.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Reason {
    /// A policy that decided.
    Policy(PolicyId),
    /// A policy that failed to evaluate.
    Error {
        /// The policy the error arose in.
        policy: PolicyId,
        /// What went wrong.
        message: String,
    },
}

/// An outcome with the reasons for it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Decision {
    /// The answer.
    pub outcome: Outcome,
    /// What decided it, and every error when one arose.
    pub reasons: Vec<Reason>,
}

impl Decision {
    /// Joins the two answers to a question a bot asks for its owner:
    /// the owner's and the bot's, allowed where both are (ADR-0362
    /// decision 6). An allow names the reasons of both, and a deny
    /// those of each side that denied.
    #[must_use]
    pub fn both(owner: Self, bot: Self) -> Self {
        let denying = |side: Self| match side.outcome {
            Outcome::Allow => Vec::new(),
            Outcome::Deny => side.reasons,
        };
        if owner.outcome == Outcome::Allow && bot.outcome == Outcome::Allow {
            return Self {
                outcome: Outcome::Allow,
                reasons: [owner.reasons, bot.reasons].concat(),
            };
        }
        Self {
            outcome: Outcome::Deny,
            reasons: [denying(owner), denying(bot)].concat(),
        }
    }

    /// Joins the two answers to one question asked twice: of the
    /// versions stored before the actions were divided by the earlier
    /// action, and of those stored since by the part. A `forbid` or an
    /// error in either denies, and else a `permit` in either allows.
    pub(crate) fn either(before: Self, now: Self) -> Self {
        let failed = |side: &Self| {
            side.reasons
                .iter()
                .any(|reason| matches!(reason, Reason::Error { .. }))
        };
        // A deny with a reason is a `forbid` that matched, one without
        // is that nothing permits.
        let forbidden = |side: &Self| side.outcome == Outcome::Deny && !side.reasons.is_empty();
        let outcome =
            if forbidden(&before) || forbidden(&now) || failed(&before) || failed(&now) {
                Outcome::Deny
            } else if before.outcome == Outcome::Allow || now.outcome == Outcome::Allow {
                Outcome::Allow
            } else {
                Outcome::Deny
            };
        let mut reasons: Vec<Reason> = Vec::new();
        for side in [before, now] {
            if side.outcome == outcome {
                for reason in side.reasons {
                    if !reasons.contains(&reason) {
                        reasons.push(reason);
                    }
                }
            }
        }
        Self { outcome, reasons }
    }

    /// Reads Cedar's response, failing closed: Cedar skips a policy
    /// that errors, so a `forbid` that errored would leave its permit
    /// standing.
    pub(crate) fn from_response(response: &Response) -> Self {
        let errors: Vec<Reason> = response
            .diagnostics()
            .errors()
            .map(|error| match error {
                AuthorizationError::PolicyEvaluationError(failure) => Reason::Error {
                    policy: failure.policy_id().clone(),
                    message: failure.to_string(),
                },
            })
            .collect();
        if !errors.is_empty() {
            return Self {
                outcome: Outcome::Deny,
                reasons: errors,
            };
        }
        Self {
            outcome: match response.decision() {
                CedarDecision::Allow => Outcome::Allow,
                CedarDecision::Deny => Outcome::Deny,
            },
            reasons: response
                .diagnostics()
                .reason()
                .cloned()
                .map(Reason::Policy)
                .collect(),
        }
    }
}

#[cfg(test)]
mod tests {
    use cedar_policy::PolicyId;

    use super::{Decision, Outcome, Reason};

    fn answer(outcome: Outcome, policy: &str) -> Decision {
        Decision {
            outcome,
            reasons: vec![Reason::Policy(PolicyId::new(policy))],
        }
    }

    #[test]
    fn both_sides_allowing_allow_with_the_reasons_of_both() {
        let joined = Decision::both(
            answer(Outcome::Allow, "owner"),
            answer(Outcome::Allow, "bot"),
        );

        assert_eq!(joined.outcome, Outcome::Allow);
        assert_eq!(
            joined.reasons,
            [
                Reason::Policy(PolicyId::new("owner")),
                Reason::Policy(PolicyId::new("bot"))
            ]
        );
    }

    #[test]
    fn either_side_denying_denies_with_the_reasons_of_the_sides_that_denied() {
        for (owner, bot, reasons) in [
            (Outcome::Deny, Outcome::Allow, vec!["owner"]),
            (Outcome::Allow, Outcome::Deny, vec!["bot"]),
            (Outcome::Deny, Outcome::Deny, vec!["owner", "bot"]),
        ] {
            let joined = Decision::both(answer(owner, "owner"), answer(bot, "bot"));

            assert_eq!(joined.outcome, Outcome::Deny, "{owner:?} {bot:?}");
            let named: Vec<Reason> = reasons
                .into_iter()
                .map(|id| Reason::Policy(PolicyId::new(id)))
                .collect();
            assert_eq!(joined.reasons, named, "{owner:?} {bot:?}");
        }
    }
}
