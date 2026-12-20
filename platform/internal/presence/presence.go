// Package presence owns whether the members and bots of an organization
// are online, and what each has been given to do (ADR-0278).
//
// A person and a bot are the same kind of participant, as they are in
// the chat (ADR-0274): both have a dot and both have work. What a
// participant reports is a status and the moment it was reported; the
// status that holds is read against the clock here, so one who stops
// reporting is offline without a write.
package presence

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Limits.
const (
	// TTL is how long a report holds: a participant whose last report is
	// older is offline. A client reports about every half of it.
	TTL = 90 * time.Second
	// MinGap is the least time between two writes of the same status for
	// one participant, and MinChangeGap between two changes of status: a
	// report that comes sooner is accepted and changes nothing, so a
	// client, however many tabs it has open, cannot make the store write
	// faster than this (ADR-0278).
	MinGap       = 10 * time.Second
	MinChangeGap = 2 * time.Second
	// MaxTitle and MaxContext bound a work item's two lines.
	MaxTitle   = 200
	MaxContext = 200
	// MaxItems is how many work items one list holds.
	MaxItems = 200
)

// Sentinel errors.
var (
	ErrStatus      = errorx.NewWithCode(errorx.KindInvalidArgument, "presence.status", "presence is online, away or offline", nil)
	ErrParticipant = errorx.NewWithCode(errorx.KindNotFound, "presence.participant_not_found", "member or bot not found", nil)
	ErrTitle       = errorx.NewWithCode(errorx.KindInvalidArgument, "work.title_invalid", "a work item has a title of up to 200 characters", nil)
	ErrContext     = errorx.NewWithCode(errorx.KindInvalidArgument, "work.context_invalid", "a work item's context is up to 200 characters", nil)
	ErrEncoding    = errorx.NewWithCode(errorx.KindInvalidArgument, "work.encoding", "text is UTF-8 without control characters", nil)
	ErrState       = errorx.NewWithCode(errorx.KindInvalidArgument, "work.state", "a work item is working, waiting or done", nil)
	ErrNoItem      = errorx.NewWithCode(errorx.KindNotFound, "work.not_found", "work item not found", nil)
)

// Status is what a participant reports about themselves.
type Status string

// The statuses.
const (
	Online  Status = "online"
	Away    Status = "away"
	Offline Status = "offline"
)

// ParseStatus answers s as a status, or ErrStatus.
func ParseStatus(s string) (Status, error) {
	switch v := Status(s); v {
	case Online, Away, Offline:
		return v, nil
	}
	return "", ErrStatus
}

// Entry is one participant's last report.
type Entry struct {
	Who    string
	Status Status
	SeenAt time.Time
}

// Effective is the status that holds at now: what was reported while
// the report is fresh, offline once it is not.
func (e Entry) Effective(now time.Time) Status {
	if e.Status == Offline || now.Sub(e.SeenAt) > TTL {
		return Offline
	}
	return e.Status
}

// State is where a work item stands.
type State string

// The states.
const (
	Working State = "working"
	Waiting State = "waiting"
	Done    State = "done"
)

// ParseState answers s as a state, or ErrState.
func ParseState(s string) (State, error) {
	switch v := State(s); v {
	case Working, Waiting, Done:
		return v, nil
	}
	return "", ErrState
}

// Item is one thing a participant has been given to do.
type Item struct {
	ID       string
	Assignee string
	GivenBy  string
	Title    string
	// Context says where it lives, such as the product and process it
	// belongs to; empty for none.
	Context   string
	State     State
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Draft is a work item to be given.
type Draft struct {
	Assignee string
	Title    string
	Context  string
}

// Store keeps the organizations' presence and work. Every read and
// write is of one organization, and one organization's participant never
// reaches another's.
type Store interface {
	// Participant answers whether who is a member, a bot or an active
	// registered bot of the organization.
	Participant(ctx context.Context, org grn.GRN, who string) (bool, error)
	// ActiveBot answers whether who is an active registered bot of the
	// organization. Who may act for it is the policy service's to
	// decide, not this store's (ADR-0351).
	ActiveBot(ctx context.Context, org grn.GRN, who string) (bool, error)
	// Report keeps who's status as seen at now, unless a write of the
	// same status is under MinGap old or a change of status under
	// MinChangeGap.
	Report(ctx context.Context, org grn.GRN, who string, s Status, now time.Time) error
	// Entries answers the last report of every participant of the
	// organization who has reported; one who left is not among them.
	Entries(ctx context.Context, org grn.GRN) ([]Entry, error)
	// Give keeps d from givenBy, which the caller has checked, working.
	Give(ctx context.Context, org grn.GRN, givenBy string, d Draft) (Item, error)
	// Items answers the work items of assignee, the open ones first and
	// each group newest first, at most MaxItems.
	Items(ctx context.Context, org grn.GRN, assignee string) ([]Item, error)
	// Item answers one work item, ErrNoItem when the organization holds
	// none by that identifier.
	Item(ctx context.Context, org grn.GRN, id string) (Item, error)
	// Change moves a work item to state s.
	Change(ctx context.Context, org grn.GRN, id string, s State) (Item, error)
}

// Line answers s as a work item's title or context: UTF-8 without
// control characters, trimmed, at most max characters. A title is
// required.
func Line(s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", ErrEncoding
	}
	if utf8.RuneCountInString(s) > max {
		if required {
			return "", ErrTitle
		}
		return "", ErrContext
	}
	if required && s == "" {
		return "", ErrTitle
	}
	return s, nil
}
