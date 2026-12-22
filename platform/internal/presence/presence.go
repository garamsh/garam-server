// Package presence owns whether the members and bots of an organization
// are online or at work, and what each has been given to do (ADR-0278,
// ADR-0395).
//
// A person and a bot are the same kind of participant, as they are in
// the chat (ADR-0274): both have a status and both have work. What runs
// a participant is a runner. It says a status and holds it for as long
// as it is heard from: the status that holds is read against the clock
// here, so one whose runner is silent is offline without a write.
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
	// TTL is how long what a runner said holds after it was last heard.
	// A client reports about every half of it.
	TTL = 90 * time.Second
	// MinGap is the least time between two writes of the same status by
	// one runner: a report that comes sooner is accepted and changes
	// nothing, so a client, however many tabs it has open, cannot make
	// the store write faster than this (ADR-0278). A change is always
	// kept (ADR-0395 decision 2).
	MinGap = 10 * time.Second
	// RunnerKept is how long a runner that is not heard is kept, for when
	// its participants were last seen.
	RunnerKept = 30 * 24 * time.Hour
	// MaxBots is how many bots one report of a PC names.
	MaxBots = 1000
	// MaxTitle and MaxContext bound a work item's two lines.
	MaxTitle   = 200
	MaxContext = 200
	// MaxItems is how many work items one list holds.
	MaxItems = 200
)

// Sentinel errors.
var (
	ErrStatus      = errorx.NewWithCode(errorx.KindInvalidArgument, "presence.status", "presence is online, away or offline", nil)
	ErrBotStatus   = errorx.NewWithCode(errorx.KindInvalidArgument, "presence.status", "a bot is online, working or offline", nil)
	ErrPage        = errorx.NewWithCode(errorx.KindInvalidArgument, "presence.page", "a page is named by its ID, with working alone", nil)
	ErrParticipant = errorx.NewWithCode(errorx.KindNotFound, "presence.participant_not_found", "member or bot not found", nil)
	ErrTitle       = errorx.NewWithCode(errorx.KindInvalidArgument, "work.title_invalid", "a work item has a title of up to 200 characters", nil)
	ErrContext     = errorx.NewWithCode(errorx.KindInvalidArgument, "work.context_invalid", "a work item's context is up to 200 characters", nil)
	ErrEncoding    = errorx.NewWithCode(errorx.KindInvalidArgument, "work.encoding", "text is UTF-8 without control characters", nil)
	ErrState       = errorx.NewWithCode(errorx.KindInvalidArgument, "work.state", "a work item is working, waiting or done", nil)
	ErrNoItem      = errorx.NewWithCode(errorx.KindNotFound, "work.not_found", "work item not found", nil)
)

// Status is what a participant is told to be.
type Status string

// The statuses. AtWork is a bot's alone.
const (
	Online  Status = "online"
	Away    Status = "away"
	AtWork  Status = "working"
	Offline Status = "offline"
)

// ParseStatus answers s as a status a person's client reports, or
// ErrStatus.
func ParseStatus(s string) (Status, error) {
	switch v := Status(s); v {
	case Online, Away, Offline:
		return v, nil
	}
	return "", ErrStatus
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
	// Report keeps what a runner of one participant says at now, unless
	// it said the same under MinGap ago.
	Report(ctx context.Context, w Word, now time.Time) error
	// ReportPC keeps what a PC says of its bots at now, as PCReport has
	// it, and answers the revision it holds of the PC after it.
	ReportPC(ctx context.Context, p PCReport, now time.Time) (int64, error)
	// Entries answers the status that holds at now of every participant
	// of the organization a runner has said one of, by GRN; one who left
	// is not among them.
	Entries(ctx context.Context, org grn.GRN, now time.Time) ([]Entry, error)
	// OwnBots answers the status that holds at now of each of a person's
	// own bots that a runner has said one of.
	OwnBots(ctx context.Context, bots []grn.GRN, now time.Time) (map[grn.GRN]Status, error)
	// ActiveBots answers which of bots are active registered bots of the
	// organization.
	ActiveBots(ctx context.Context, org grn.GRN, bots []grn.GRN) ([]grn.GRN, error)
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
