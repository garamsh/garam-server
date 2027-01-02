package chat

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/grn"
)

const (
	// EarlierBytes bounds the text of what was said before a turn.
	EarlierBytes = 64 << 10
	// EarlierMessages bounds how many messages are read for it.
	EarlierMessages = 500
)

// Uttered is one message of a conversation: who wrote it, when and what.
type Uttered struct {
	Who  string
	At   time.Time
	Body string
}

// Earlier is what was said before a turn, and whether older messages, or
// part of one, were left out.
type Earlier struct {
	Text      string
	Truncated bool
}

// History reads what was said before a turn.
type History interface {
	// Earlier answers what the person of the turn and the bot wrote to
	// each other before it (ADR-0526 decision 9), and gives the turn's
	// run the mark of outside words where a message read bears it. It is
	// ErrNoTurn for a turn that is not in the bot's hand or is neither
	// a person's nor an automation's, and ErrStaleTurn for a claim that
	// is no longer the turn's.
	Earlier(ctx context.Context, bot grn.GRN, turn, claim string) (Earlier, error)
}

// SaidBefore puts newest, the newest first, into the text a bot reads,
// oldest first, keeping the newest that fit in [EarlierBytes]. more says
// that there are messages older than those of newest.
func SaidBefore(newest []Uttered, more bool) Earlier {
	out := Earlier{Truncated: more}
	var kept []string
	size := 0
	for _, s := range newest {
		block := "[" + s.At.UTC().Format(time.RFC3339) + "] " + s.Who + "\n" + s.Body
		if len(kept) > 0 {
			size += len("\n\n")
		}
		if size+len(block) > EarlierBytes {
			out.Truncated = true
			// The newest message is answered in part rather than not
			// at all.
			if len(kept) == 0 {
				end := EarlierBytes
				for !utf8.RuneStart(block[end]) {
					end--
				}
				kept = append(kept, block[:end])
			}
			break
		}
		size += len(block)
		kept = append(kept, block)
	}
	slices.Reverse(kept)
	out.Text = strings.Join(kept, "\n\n")
	return out
}
