use decision::Error;
use tonic::Status;

use crate::caller::Refusal;
use crate::parties::Party;

/// Everything a handler can fail with.
#[derive(Debug, thiserror::Error)]
pub(crate) enum ServiceError {
    /// The caller did not authenticate.
    #[error("the caller is not authenticated")]
    Unauthenticated(#[source] Refusal),
    /// A question lacks a field neither it nor the request states.
    #[error("{0} is required")]
    Missing(&'static str),
    /// A body that is not a request of its binding.
    #[error("the body is not a valid request: {0}")]
    Malformed(String),
    /// A caller sent grounds a decision reads for itself (ADR-0130 §8).
    #[error("{0} is not accepted")]
    Grounds(&'static str),
    /// A question's actor that is not a bot this service can name
    /// (ADR-0366).
    #[error("the actor is refused: {0}")]
    Actor(&'static str),
    /// A question's actor that is a bot of someone other than its
    /// subject, or that this service holds none of (ADR-0366).
    #[error("the actor is refused: its bot is not the subject's")]
    ActorNotSubjects,
    /// A write to an entity type another service owns (ADR-0130 §8).
    #[error("this caller does not own {0}")]
    NotOwned(String),
    /// A scoped caller reaching beyond its service or organization.
    #[error("{0} is outside what this caller may reach")]
    OutOfScope(&'static str),
    /// A batch past the bound.
    #[error("a request holds at most {max} evaluations")]
    TooManyEvaluations {
        /// The bound.
        max: usize,
    },
    /// A write past the bound.
    #[error("a request holds at most {max} changes")]
    TooManyChanges {
        /// The bound.
        max: usize,
    },
    /// More organizations than one call may say it carried.
    #[error("a request holds at most {max} organizations")]
    TooManyOrgs {
        /// The bound.
        max: usize,
    },
    /// The service was given no store to write policies to.
    #[error("this service writes no policies")]
    WritesUnavailable,
    /// The service was given no recorder to read audit records from.
    #[error("this service keeps no audit records")]
    AuditUnavailable,
    /// What a trial asks about is not the asker's to see, or is not
    /// there: the two are answered alike (ADR-0430).
    #[error("there is nothing here for you to try")]
    NotTriable,
    /// A new name past the most a policy's name holds.
    #[error("a policy's name is at most {} characters", audit::NAME_MAX)]
    NameTooLong,
    /// A trial of a person taking an action a person takes only as the
    /// owner a bot acts for.
    #[error("this action is tried with a bot")]
    TriedWithABot,
    /// A trial whose record could not be written.
    #[error("the trial could not be recorded")]
    TrialUnrecorded(#[source] audit::Error),
    /// The audit records could not be read.
    #[error(transparent)]
    Audit(#[from] audit::Error),
    /// A write or read that names no writer, past a role link's write
    /// from a membership.
    #[error("a writer is required: only a role link's write from a membership has none")]
    NoWriter,
    /// The engine denied one of a call's parties the action on the
    /// organization.
    #[error("{writer} is denied {action} on the organization")]
    WriterDenied {
        /// Of whom it is denied.
        writer: Party,
        /// The action asked.
        action: &'static str,
    },
    /// A purge would take a guardrail that names what is deleted, and a
    /// party may not delete it.
    #[error("{writer} is denied {action} on the guardrail {policy}, which names what is deleted")]
    GuardrailNamed {
        /// Of whom it is denied.
        writer: Party,
        /// The action asked.
        action: &'static str,
        /// The guardrail's GRN.
        policy: String,
    },
    /// A role is linked only by parties that all hold it.
    #[error("{writer} does not hold the role {role:?}")]
    RoleNotHeld {
        /// Who does not hold it.
        writer: Party,
        /// The role the link names.
        role: decision::Role,
    },
    /// An identifier reserved to a role link the platform derives,
    /// written by anyone else or holding another body (ADR-0161,
    /// ADR-0163).
    #[error("{0} is reserved for a role link the platform derives, which it alone writes")]
    Reserved(String),
    /// A write rests on a change of the organization the service was not
    /// told of yet (ADR-0473 decision 7).
    #[error("the service has yet to be told of a change of the organization this write rests on")]
    Behind,
    /// The policy store refused or failed.
    #[error(transparent)]
    Policy(#[from] grant::Error),
    /// The entity store failed.
    #[error(transparent)]
    EntityWrite(entity::Error),
    /// The domain refused or failed.
    #[error(transparent)]
    Decision(#[from] Error),
}

impl ServiceError {
    /// A denial, said of the guardrail `policy` that a purge would take.
    pub(crate) fn naming(self, policy: &str) -> Self {
        match self {
            Self::WriterDenied { writer, action } => Self::GuardrailNamed {
                writer,
                action,
                policy: policy.to_owned(),
            },
            other => other,
        }
    }
}

impl ServiceError {
    /// Whether the fault is in the question, so a batch answers it in
    /// that entry and goes on. A store failure is no such thing: it
    /// fails the call, as `READ_CURRENT` promises.
    pub(crate) fn is_the_questions(&self) -> bool {
        matches!(
            self,
            Self::Missing(_)
                | Self::Grounds(_)
                | Self::Actor(_)
                | Self::ActorNotSubjects
                | Self::Decision(
                    Error::Evaluation(_) | Error::PrincipalNotApplicable(_) | Error::Entities(_)
                )
        )
    }
}

/// The one place an error becomes a gRPC status. The codes are the
/// platform's error kinds, and what a status withholds the log carries.
pub(crate) fn to_status(error: &ServiceError) -> Status {
    match error {
        ServiceError::Unauthenticated(Refusal::UnknownService) => {
            tracing::info!(error = ?error, "refused a service this one does not serve");
            Status::permission_denied("this service does not serve the caller")
        }
        ServiceError::Unauthenticated(Refusal::NotReady) => {
            tracing::warn!("refused a caller: the issuer's keys are not loaded");
            Status::unavailable("this service has no keys to verify tokens yet")
        }
        ServiceError::WritesUnavailable => {
            tracing::error!(error = ?error, "a write reached a service with no store");
            Status::unavailable("this service writes no policies")
        }
        ServiceError::AuditUnavailable | ServiceError::Audit(_) => {
            tracing::error!(error = ?error, "the audit records could not be read");
            Status::unavailable("the policy service could not read its audit records")
        }
        ServiceError::NotTriable => {
            tracing::info!("refused a trial");
            Status::not_found(error.to_string())
        }
        ServiceError::TrialUnrecorded(_) => {
            tracing::error!(error = ?error, "a trial could not be recorded");
            Status::unavailable("the policy service could not record the trial")
        }
        ServiceError::Policy(inner) => policy_status(error, inner),
        ServiceError::WriterDenied {
            writer: party @ (Party::Bot | Party::Asker),
            ..
        }
        | ServiceError::GuardrailNamed {
            writer: party @ (Party::Bot | Party::Asker),
            ..
        }
        | ServiceError::RoleNotHeld {
            writer: party @ (Party::Bot | Party::Asker),
            ..
        } => {
            tracing::info!(error = ?error, "refused a bot, or one who asked it");
            let reason = match party {
                Party::Bot => BOT_DENIED,
                _ => ASKER_DENIED,
            };
            refused_for(tonic::Code::PermissionDenied, error, reason)
        }
        ServiceError::Behind => {
            tracing::info!("refused a write that comes before what it rests on");
            refused_for(tonic::Code::FailedPrecondition, error, BEHIND)
        }
        ServiceError::NoWriter
        | ServiceError::WriterDenied { .. }
        | ServiceError::GuardrailNamed { .. }
        | ServiceError::RoleNotHeld { .. }
        | ServiceError::Reserved(_) => {
            tracing::info!(error = ?error, "refused a writer");
            Status::permission_denied(error.to_string())
        }
        ServiceError::NotOwned(_) | ServiceError::OutOfScope(_) => {
            tracing::info!(error = ?error, "refused a write");
            Status::permission_denied(error.to_string())
        }
        ServiceError::Unauthenticated(_) => {
            tracing::info!(error = ?error, "refused a caller");
            Status::unauthenticated(error.to_string())
        }
        ServiceError::Decision(Error::PrincipalNotApplicable(_)) => {
            tracing::info!(error = ?error, "refused a question: the action does not apply to the principal");
            refused_for(
                tonic::Code::InvalidArgument,
                error,
                PRINCIPAL_NOT_APPLICABLE,
            )
        }
        ServiceError::ActorNotSubjects => {
            tracing::info!(error = ?error, "refused a question: its bot is not the subject's");
            refused_for(tonic::Code::InvalidArgument, error, ACTOR_NOT_SUBJECTS)
        }
        ServiceError::Missing(_)
        | ServiceError::Malformed(_)
        | ServiceError::Grounds(_)
        | ServiceError::Actor(_)
        | ServiceError::TriedWithABot
        | ServiceError::NameTooLong
        | ServiceError::TooManyEvaluations { .. }
        | ServiceError::TooManyChanges { .. }
        | ServiceError::TooManyOrgs { .. }
        | ServiceError::Decision(Error::Evaluation(_) | Error::Entities(_)) => {
            tracing::info!(error = ?error, "refused a question");
            Status::invalid_argument(error.to_string())
        }
        ServiceError::EntityWrite(_) => {
            tracing::error!(error = ?error, "a change could not be written");
            Status::unavailable("the policy service could not write its stores")
        }
        ServiceError::Decision(Error::EntityRead(_) | Error::PolicyRead(_)) => {
            tracing::error!(error = ?error, "a store could not be read");
            Status::unavailable("the policy service could not read its stores")
        }
        ServiceError::Decision(
            Error::Schema(_)
            | Error::SystemTier(_)
            | Error::RoleLinkPrincipal { .. }
            | Error::RoleLinkScope { .. }
            | Error::RoleLinkRole { .. }
            | Error::Validation(_)
            | Error::Composition { .. },
        ) => {
            tracing::error!(error = ?error, "a decision could not be composed");
            Status::internal("the policy service could not decide")
        }
    }
}

/// The reason of the `google.rpc.ErrorInfo` a refusal for a principal
/// the action does not apply to carries (ADR-0167).
pub(crate) const PRINCIPAL_NOT_APPLICABLE: &str = "PRINCIPAL_NOT_APPLICABLE";

/// The reason a refusal of a bot that is not its subject's carries, so
/// the platform answers it as a refusal and not as a failure to ask.
pub(crate) const ACTOR_NOT_SUBJECTS: &str = "ACTOR_NOT_SUBJECTS";

/// The reasons a call is refused of the bot it names as its actor, and
/// of one of those who asked that bot, so the platform tells each apart
/// from a refusal of the writer.
pub(crate) const BOT_DENIED: &str = "BOT_DENIED";
pub(crate) const ASKER_DENIED: &str = "ASKER_DENIED";

/// The reason a write carries that is refused since the service is behind,
/// so the platform answers that it is to be asked for again.
pub(crate) const BEHIND: &str = "BEHIND";

/// The domain of those `ErrorInfo`s: whose reason it is.
pub(crate) const REASON_DOMAIN: &str = "garam.policy.v1";

/// `google.rpc.Status`, the message `grpc-status-details-bin` holds.
#[derive(Clone, PartialEq, prost::Message)]
struct RpcStatus {
    #[prost(int32, tag = "1")]
    code: i32,
    #[prost(string, tag = "2")]
    message: String,
    #[prost(message, repeated, tag = "3")]
    details: Vec<prost_types::Any>,
}

/// `google.rpc.ErrorInfo`: a stable reason and the domain it belongs to.
#[derive(Clone, PartialEq, prost::Message)]
struct ErrorInfo {
    #[prost(string, tag = "1")]
    reason: String,
    #[prost(string, tag = "2")]
    domain: String,
}

/// A refusal under `code` with the cause
/// named in an `ErrorInfo` detail so a client reads it without reading
/// the message (ADR-0167).
fn refused_for(code: tonic::Code, error: &ServiceError, reason: &str) -> Status {
    use prost::Message;
    let message = error.to_string();
    let info = ErrorInfo {
        reason: reason.to_owned(),
        domain: REASON_DOMAIN.to_owned(),
    };
    let details = RpcStatus {
        code: code as i32,
        message: message.clone(),
        details: vec![prost_types::Any {
            type_url: "type.googleapis.com/google.rpc.ErrorInfo".to_owned(),
            value: info.encode_to_vec(),
        }],
    };
    Status::with_details(code, message, details.encode_to_vec().into())
}

/// What a refusal or failure of the policy store is on the wire: the
/// writer's mistakes are the platform's error kinds, and what a status
/// withholds the log carries.
fn policy_status(error: &ServiceError, inner: &grant::Error) -> Status {
    use grant::Error as G;
    match inner {
        G::PermitDenied { .. } | G::PermitRight | G::PermitNeedsRight(_) => {
            tracing::info!(error = ?error, "refused a permit");
            Status::permission_denied(error.to_string())
        }
        G::NotFound(_) | G::NoSuchVersion { .. } => {
            tracing::info!(error = ?error, "named no policy");
            Status::not_found(error.to_string())
        }
        G::AlreadyExists(_) => {
            tracing::info!(error = ?error, "named a policy twice");
            Status::already_exists(error.to_string())
        }
        G::GuardrailSyntax(_)
        | G::GuardrailPermits
        | G::GuardrailTooDeep
        | G::PermitSyntax(_)
        | G::PermitForbids
        | G::PermitTooDeep
        | G::PermitResourceUnscoped
        | G::PermitResourceByType(_)
        | G::ForeignEntity(_)
        | G::ForeignPolicy(_)
        | G::KindChange(_)
        | G::DividedName { .. }
        | G::Refused(_) => {
            tracing::info!(error = ?error, "refused a policy");
            Status::invalid_argument(error.to_string())
        }
        G::PermitEvaluation(_) | G::StoredBody { .. } | G::Store(_) | G::Lock(_) | G::Record(_) => {
            tracing::error!(error = ?error, "a policy could not be written or read");
            Status::unavailable("the policy service could not read or write its policies")
        }
    }
}

#[cfg(test)]
mod tests {
    use prost::Message;

    use super::*;

    fn cause() -> decision::Cause {
        "the cause".into()
    }

    fn infos(status: &Status) -> Vec<ErrorInfo> {
        RpcStatus::decode(status.details())
            .expect("the details are a google.rpc.Status")
            .details
            .iter()
            .map(|any| {
                assert_eq!(any.type_url, "type.googleapis.com/google.rpc.ErrorInfo");
                ErrorInfo::decode(any.value.as_slice()).expect("the detail is an ErrorInfo")
            })
            .collect()
    }

    #[test]
    fn a_principal_the_action_does_not_apply_to_is_named_in_an_error_info() {
        let error = ServiceError::Decision(Error::PrincipalNotApplicable(cause()));

        let status = to_status(&error);

        assert_eq!(status.code(), tonic::Code::InvalidArgument);
        assert_eq!(
            infos(&status),
            vec![ErrorInfo {
                reason: "PRINCIPAL_NOT_APPLICABLE".into(),
                domain: "garam.policy.v1".into(),
            }]
        );
        assert!(error.is_the_questions());
    }

    #[test]
    fn a_bot_that_is_not_the_subjects_is_named_in_an_error_info() {
        let error = ServiceError::ActorNotSubjects;

        let status = to_status(&error);

        assert_eq!(status.code(), tonic::Code::InvalidArgument);
        assert_eq!(
            infos(&status),
            vec![ErrorInfo {
                reason: "ACTOR_NOT_SUBJECTS".into(),
                domain: "garam.policy.v1".into(),
            }]
        );
        assert!(error.is_the_questions());
    }

    #[test]
    fn every_other_refusal_of_a_question_names_no_cause() {
        for error in [
            ServiceError::Decision(Error::Evaluation(cause())),
            ServiceError::Decision(Error::Entities(cause())),
            ServiceError::Missing("the subject"),
            ServiceError::Actor("its type is not bot"),
        ] {
            let status = to_status(&error);

            assert_eq!(status.code(), tonic::Code::InvalidArgument, "{error:?}");
            assert!(status.details().is_empty(), "{error:?}");
        }
    }
}
