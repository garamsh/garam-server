//! Holds an organization's policies: role assignments as links to the
//! system tier's templates, `forbid` guardrails, and `permit` policies
//! scoped to the organization. Versions are append-only, and only what
//! the schema admits is written (ADR-0130, ADR-0144).

mod body;
mod check;
mod choices;
mod error;
mod grouped;
mod link_name;
mod parsed;
mod permit_right;
mod postgres;
mod step;

pub use body::{Body, BodyKind, Content};
pub use check::{Checked, Draft, Problem, Report, check, compiled};
pub use choices::{Choices, Condition, Gift, Named, Reading, Readings, Target, gives};
pub use error::Error;
pub use link_name::{
    DOCUMENT_PREFIX, RESERVED_PREFIXES, bot_owner_link_policy, is_document_policy, link_policy,
    names_document_policy, names_link, reserved, scoped_link_policy, team_link_policy,
};
pub use permit_right::{PermitRight, judge_without_permits};
pub use postgres::{
    KeptVersion, Listed, NewPolicy, OrgWrite, PolicyStore, Status, Summary, Version,
};
pub use step::{Step, action_for};
