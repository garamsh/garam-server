package policyrelay

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// AccessReader reads the policy service's lines of an organization's
// access log: rules' writes and denials (ADR-0473 decision 15).
type AccessReader interface {
	// ListAccess answers the records under q, newest first by when each
	// began. The service decides `iam:audit.read` on the organization
	// for the reader, and for the bot reading for them.
	ListAccess(ctx context.Context, q AccessQuery) (Accessed, error)
}

// AccessQuery is one page's question.
type AccessQuery struct {
	// Reader is who asks, and Actor the bot reading for them, zero where
	// none does.
	Reader, Actor, Org grn.GRN
	// Who keeps the records naming one of them as subject, actor or
	// asker, and every record where empty.
	Who []string
	// WhoKind is "", "person" or "bot".
	WhoKind string
	// Search, where set, keeps what it matches.
	Search *AccessSearch
	// Writes and Denials say which records are asked, and Actions keeps
	// the denials of these actions, every denial where empty.
	Writes, Denials bool
	Actions         []string
	// From is included and To is not; a zero one bounds nothing.
	From, To time.Time
	// Automatic keeps the records nobody of the organization caused, and
	// CountAutomatic counts them.
	Automatic, CountAutomatic bool
	// Before keeps the records after this place in the order, nil for
	// the first page.
	Before *AccessPosition
	// Limit is the most records answered.
	Limit int
}

// AccessSearch is what a search by name found: the GRNs so named, and
// the text a name a record holds must contain, empty where the reader
// may not read those names.
type AccessSearch struct {
	GRNs []string
	Name string
}

// AccessPosition is a place in the order: a record follows it where its
// (FirstAt, ID) is below (At, ID).
type AccessPosition struct {
	At time.Time
	ID int64
}

// Accessed is what a question read.
type Accessed struct {
	Records []AuditRecord
	// DeniedIncomplete says that denials of the time asked were counted
	// and not kept.
	DeniedIncomplete bool
	// AutomaticCount is set where the question asked for it.
	AutomaticCount int
}
