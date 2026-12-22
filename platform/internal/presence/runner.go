package presence

import (
	"cmp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Doing is a bot's status and the page it works on, empty for none.
type Doing struct {
	Status Status
	Page   string
}

// ParseDoing answers what a bot's runner says of it, or ErrBotStatus or
// ErrPage.
func ParseDoing(status string, page *string) (Doing, error) {
	d := Doing{Status: Status(status)}
	switch d.Status {
	case Online, Away, AtWork, Offline:
	default:
		return Doing{}, ErrBotStatus
	}
	if page == nil {
		return d, nil
	}
	id, err := uuid.Parse(*page)
	if err != nil || d.Status != AtWork {
		return Doing{}, ErrPage
	}
	d.Page = id.String()
	return d, nil
}

// Word is what a runner of one participant says of them. A page is kept
// only where it is of Org.
type Word struct {
	Runner string
	// Owner is who the runner is of: the person or the bot.
	Owner grn.GRN
	Org   grn.GRN
	Who   string
	Doing
}

// PersonWord is a word of a person's session in one organization. Two
// browsers are two runners, so closing one leaves the other's.
func PersonWord(org, who grn.GRN, session string, s Status) Word {
	return Word{Runner: "person/" + session + "/" + org.String(), Owner: who, Org: org, Who: who.String(), Doing: Doing{Status: s}}
}

// BotWord is a word of the one process that runs a bot. A process that
// takes its place takes over its runner.
func BotWord(org, bot grn.GRN, d Doing) Word {
	return Word{Runner: "bot/" + bot.String(), Owner: bot, Org: org, Who: bot.String(), Doing: d}
}

// PCReport is what a PC says of its bots in one request (ADR-0395
// decision 2). Revision counts the PC's changes. Where Changed, it is
// the count they make it, and Bots, those of them the PC may report
// for, are kept where garam holds the one before it. With All they are
// every bot of the PC and always kept, and a bot garam had of it that
// is not among them is offline. With neither the PC says that it is
// still there.
type PCReport struct {
	Session  string
	Owner    grn.GRN
	Revision int64
	Changed  bool
	Bots     []PCBot
	All      bool
}

// PCBot is one bot of a PC. Org is zero for a person's own bot.
type PCBot struct {
	Bot grn.GRN
	Org grn.GRN
	Doing
}

// Runner is what the PC's session is kept under. It is apart from the
// person's own word, which a PC that quits does not end.
func (p PCReport) Runner() string { return "pc/" + p.Session }

// Keeps reports whether p's bots are kept where garam holds the
// revision held.
func (p PCReport) Keeps(held int64) bool {
	return p.All || p.Changed && held == p.Revision-1
}

// Said is what one runner last said of a participant and when it was
// last heard.
type Said struct {
	Who   string
	Since time.Time
	Heard time.Time
	Doing
}

// Entry is the status that holds of a participant.
type Entry struct {
	Who    string
	Since  time.Time
	SeenAt time.Time
	// Until is when the status may be another with nothing said: the
	// first end of a word that counts. It is zero for one offline.
	Until time.Time
	Doing
}

// Same reports whether e and o tell the same of the same participant,
// however lately either was heard.
func (e Entry) Same(o Entry) bool {
	return e.Who == o.Who && e.Doing == o.Doing && e.Since.Equal(o.Since)
}

// strength orders the statuses: where several runners say one of a
// participant, the strongest holds.
func strength(s Status) int {
	return slices.Index([]Status{Offline, Away, Online, AtWork}, s)
}

// Holding answers the status that holds at now of each participant said
// names, by GRN.
func Holding(said []Said, now time.Time) []Entry {
	byWho := map[string]Entry{}
	for _, s := range said {
		ends := s.Heard.Add(TTL)
		if s.Status != Offline && now.After(ends) {
			s.Doing, s.Since = Doing{Status: Offline}, ends
		}
		e, seen := byWho[s.Who]
		next := e
		switch {
		case !seen || strength(s.Status) > strength(e.Status):
			next = Entry{Who: s.Who, Since: s.Since, Until: e.Until, Doing: s.Doing}
		case s.Status == e.Status && s.Status == Offline:
			next.Since = later(e.Since, s.Since)
		case s.Status == e.Status:
			if s.Since.Before(e.Since) {
				next.Since = s.Since
			}
			next.Page = cmp.Or(e.Page, s.Page)
		}
		next.SeenAt = later(e.SeenAt, s.Heard)
		if s.Status != Offline && (next.Until.IsZero() || ends.Before(next.Until)) {
			next.Until = ends
		}
		byWho[s.Who] = next
	}
	out := make([]Entry, 0, len(byWho))
	for _, e := range byWho {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Who, b.Who) })
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
