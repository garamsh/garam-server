package connection

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// CardListing is which of the calls of one's chats are asked for.
type CardListing struct {
	// Bot keeps to the chat with one, and is zero for every chat.
	Bot grn.GRN
	// Open keeps to those that have not ended.
	Open bool
	// Before and BeforeID are the place of the last of the page before,
	// when it was asked and which it is, and zero at the start.
	Before   time.Time
	BeforeID string
	Max      int
}

// CardTurn is an asked call of a chat.
type CardTurn struct {
	Call uuid.UUID
	// Message is the one whose turn asked, under which it is drawn.
	Message uuid.UUID
}

// Card is the card of a call, as the person of its chat may see it.
type Card struct {
	Shown
	Message uuid.UUID
}

// Cards answers the cards of the asked calls of person's chats, the
// latest first. Who does not answer for the bot reads that it waits and
// for whom, and no argument (ADR-0477 decision 8).
func (a *Asks) Cards(ctx context.Context, org, person grn.GRN, l CardListing) ([]Card, error) {
	if a.conns == nil {
		return nil, nil
	}
	turns, err := a.store.Cards(ctx, org, person, l)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(turns))
	for i, turn := range turns {
		ids[i] = turn.Call
	}
	read, err := a.readAsked(ctx, org, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Card, len(turns))
	for i, turn := range turns {
		c, there := read.calls[turn.Call]
		if !there {
			return nil, ErrNoCall
		}
		if out[i].Shown, err = a.show(ctx, c, person, read.answerers[c.Bot], read.names); err != nil {
			return nil, err
		}
		out[i].Message = turn.Message
	}
	return out, nil
}
