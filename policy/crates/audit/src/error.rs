/// Why a record was not written or read.
#[derive(Debug, thiserror::Error)]
pub enum Error {
    /// The database failed.
    #[error("the audit store failed")]
    Store(#[source] sqlx::Error),
    /// A record that must be written before an answer cannot be.
    #[error("the record cannot be written: {0}")]
    Unrecordable(&'static str),
}
