package registration

import (
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// MaxTraces is how many access entries one bot's record holds that the
// bot wrote, MaxTraceWritesPerMinute how many it may write in a minute,
// and MaxTraceRead how many entries one read answers. A bot whose record is
// full refuses more with ErrTraceFull and the registration is marked so
// the organization sees the trace is full; nothing is dropped, so a flood
// neither erases nor hides an entry.
const (
	MaxTraces               = 10000
	MaxTraceWritesPerMinute = 60
	MaxTraceRead            = 100
)

var (
	// ErrTraceFull refuses an access entry for a bot whose record holds
	// as many as it may.
	ErrTraceFull = errorx.New(errorx.KindResourceExhausted, "the bot's access record is full")
	// ErrTraceRate refuses an access entry past the writes a bot's
	// credential may make in a minute.
	ErrTraceRate = errorx.New(errorx.KindResourceExhausted, "the bot's access record takes at most 60 entries a minute")
)

// Actor is who opened another bot's mailbox or chat.
type Actor string

const (
	// ActorOwner is the PC's owner, who may enter every bot on it.
	ActorOwner Actor = "owner"
	// ActorPersonalBot is a personal bot acting for the PC's owner.
	ActorPersonalBot Actor = "personal_bot"
)

// Target is what was opened.
type Target string

const (
	TargetMailbox Target = "mailbox"
	TargetChat    Target = "chat"
	// TargetCredential is the owner having collected a new credential for
	// the bot. Nothing writes it now (ADR-0377); entries written while
	// a bot held a credential of its own are still read.
	TargetCredential Target = "credential"
)

// Access is one entry of a registered bot's access record: the owner or
// their personal bot opened its mailbox or chat (ADR-0255).
type Access struct {
	ID         string
	Bot        grn.GRN
	Actor      Actor
	Target     Target
	OpenedAt   time.Time
	RecordedAt time.Time
}

// ValidateAccess refuses an entry naming an actor or a target garam
// does not know, or a time that is zero or later than now plus the
// skew a clock may be off by.
func ValidateAccess(actor Actor, target Target, openedAt, now time.Time) error {
	if actor != ActorOwner && actor != ActorPersonalBot {
		return errorx.New(errorx.KindInvalidArgument, "an actor is owner or personal_bot")
	}
	if target != TargetMailbox && target != TargetChat {
		return errorx.New(errorx.KindInvalidArgument, "a target is mailbox or chat")
	}
	if openedAt.Before(now.AddDate(-1, 0, 0)) || openedAt.After(now.Add(5*time.Minute)) {
		return errorx.New(errorx.KindInvalidArgument, "openedAt is a time within the last year that has passed")
	}
	return nil
}
