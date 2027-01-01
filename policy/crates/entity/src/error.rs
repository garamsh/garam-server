/// Why a write or a read of the entity store failed.
#[derive(Debug, thiserror::Error)]
pub enum Error {
    /// The entity does not fit the schema.
    #[error("the entity does not fit the schema")]
    Refused(#[source] decision::Error),
    /// An `Org` names an organization or members other than its own.
    #[error("an organization carries itself and its own members")]
    OrgNotItself,
    /// An attribute belongs to a type this entity is not:
    /// `operations` to an `Operator` or an `Installation`.
    #[error("{0} is an attribute of another type")]
    Attribute(&'static str),
    /// An operation no operator may hold.
    #[error("{0} is not an operation an operator may hold")]
    NotDelegable(String),
    /// A stored document no longer parses.
    #[error("the stored entities do not fit the schema")]
    Stored(#[source] decision::Error),
    /// A slice was asked of a read that did not name its entities.
    #[error("the entity was not named when the batch was read")]
    NotNamed,
    /// A stored reference names no entity.
    #[error("a stored reference does not parse")]
    Reference(#[source] decision::Cause),
    /// The store failed.
    #[error("the entity store failed")]
    Store(#[source] sqlx::Error),
}
