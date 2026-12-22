package blob

import "fmt"

// NotDeletedError is a Delete that the store answered in part: it names
// the objects that remain, and every other one asked for is gone.
type NotDeletedError struct {
	error
	Names []string
}

// NotDeleted answers for the objects names, of which cause says why.
func NotDeleted(names []string, cause error) *NotDeletedError {
	return &NotDeletedError{cause, names}
}

// Error counts the objects that remain.
func (e *NotDeletedError) Error() string {
	return fmt.Sprintf("%d objects were not deleted: %s", len(e.Names), e.error)
}

// Unwrap answers the cause.
func (e *NotDeletedError) Unwrap() error { return e.error }
