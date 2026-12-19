package delivery

import (
	"os"
	"syscall"
)

// HeldExecution exposes, to the external test package, an execution
// already holding an activation whose token is token: what a queue
// presents once its loop has activated the generation, for a test of
// the queue alone.
func HeldExecution(token Token) *Execution {
	e := NewFencedExecution()
	e.hold(&Activation{ID: "held", TokenVersion: 1, Token: token})
	return e
}

// RefuseOpening makes the outbox's open of the named entry fail with
// the system's permission error while refuse answers true, as it does
// for a descriptor limit or an I/O error: a file mode cannot stand in
// for that, because a process that may override modes is refused by none.
func (o *Outbox) RefuseOpening(name string, refuse func() bool) {
	o.openFile = func(root *os.Root, entry string) (*os.File, error) {
		if entry == name && refuse() {
			return nil, &os.PathError{Op: "open", Path: entry, Err: syscall.EACCES}
		}
		return root.OpenFile(entry, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	}
}
