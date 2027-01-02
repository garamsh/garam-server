//! The record the policy service keeps for an organization (ADR-0148):
//! every write of a policy, in the transaction that makes it, and
//! every denial, collapsed and capped, for the organization's owners
//! and administrators to read. No record holds a policy's text, a
//! request's context, a token or the text of a fault: the tables have
//! no column for them. A policy tried without being stored is recorded
//! too, before it is answered, in a table of its own (ADR-0430).

mod access;
mod denial;
mod error;
mod queue;
mod read;
mod trial;
mod undo;
mod write;

pub use access::{Access, Accessed, MAX_AUTOMATIC_COUNT, Position, Search, WhoKind};
pub use denial::{
    Denial, FAULT, MAX_FIELD_BYTES, MAX_LIVE_DENIALS, Noted, QUEUE_CAPACITY, RECORD_BOUND,
    Recorded, Recorder, organization_of,
};
pub use error::Error;
pub use queue::Counts;
pub use read::{Kind, Page, RETENTION_DAYS, Record, Tied, Trialled};
pub use trial::{MAX_LIVE_TRIALS, Trial, Tried};
pub use undo::{Later, Reverse, Undoable, reverse_of, undoable};
pub use write::{NAME_MAX, Origin, Outcome, Write, Written, record_write};
