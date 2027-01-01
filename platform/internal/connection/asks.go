package connection

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Asks is what a person does with the calls that were asked, and the
// sweep of every call.
type Asks struct {
	conns *Service
	store CallStore
	rules Rules
	// flying are the calls under way, which Drain waits for.
	flying inflight
}

// NewAsks answers the asks of conns' connections. conns is nil on a
// server with no connector settings, which can still hold rows from
// when it had them: nobody can press one there, so the Inbox lists it
// without what was asked, nothing waits for a press, a chat has no card
// of it, and what would reach a service answers ErrNotConfigured. The
// sweep and the drain need no connector and go on.
func NewAsks(conns *Service, store CallStore, rules Rules) *Asks {
	return &Asks{conns: conns, store: store, rules: rules}
}

// Shown is a call as one person may see it.
type Shown struct {
	Call
	// Presses are what the call offers that person now.
	Presses []Press
	// WaitsFor is who answers for the bot, and AnsweredName the name of
	// who pressed last.
	WaitsFor     grn.GRN
	WaitsName    string
	AnsweredName string
	// Service is the service's name to show.
	Service string
}

// Get answers an asked call to who answers for the bot, whole, and to
// who asked in its run without what was asked. It is ErrNoCall for
// anybody else.
func (a *Asks) Get(ctx context.Context, org, person grn.GRN, id uuid.UUID) (Shown, error) {
	c, who, err := a.asked(ctx, org, id)
	if err != nil {
		return Shown{}, err
	}
	if person != who.Person && !slices.Contains(c.Askers, person) {
		return Shown{}, ErrNoCall
	}
	return a.show(ctx, c, person, who, map[grn.GRN]string{})
}

// Press does what who answers for the bot pressed (ADR-0477 decision 9).
// A press of another revision, or one the state does not offer, changes
// nothing and is answered with the call as it is.
func (a *Asks) Press(ctx context.Context, org, person grn.GRN, id uuid.UUID, revision int, shown string,
	press Press) (Shown, error) {
	defer a.flying.begin()()
	c, who, err := a.asked(ctx, org, id)
	if err != nil {
		return Shown{}, err
	}
	if person != who.Person {
		return Shown{}, ErrNoCall
	}
	if c.Revision != revision || !slices.Contains(presses(c.State), press) {
		return a.show(ctx, c, person, who, map[grn.GRN]string{})
	}
	if shown != c.Digest {
		return Shown{}, ErrCallChanged
	}
	to := Pressing{State: CallDenied, By: person}
	switch press {
	case PressDeny:
	case PressEnd:
		to.State = CallEnded
	case PressAllow, PressSendAgain:
		refused, err := a.refusal(ctx, c)
		if err != nil {
			return Shown{}, err
		}
		switch {
		case refused == "":
			to.State = CallHanding
		case c.State == CallWaiting:
			to.State, to.Reason = CallCanceled, refused
		default:
			to.State, to.Reason = CallEnded, refused
		}
	}
	// From the commit on, a request that is gone changes nothing of what
	// is done: a row handed over is handed to the service.
	if err := ctx.Err(); err != nil {
		return Shown{}, err
	}
	kept, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
	defer cancel()
	moved, err := a.store.Press(kept, c, to)
	if err != nil {
		return Shown{}, err
	}
	if moved && to.State == CallHanding {
		// The row as it was just written, and what was asked as it was
		// just read and checked.
		c.State, c.Reason, c.AnsweredBy = CallHanding, "", person
		c.Revision, c.Handovers = c.Revision+1, c.Handovers+1
		c = a.hand(ctx, c, c.work())
	} else if c, err = a.store.Get(kept, org, id); err != nil {
		return Shown{}, err
	}
	return a.show(context.WithoutCancel(ctx), c, person, who, map[grn.GRN]string{})
}

// asked answers a call that was asked, and who answers for its bot now.
func (a *Asks) asked(ctx context.Context, org grn.GRN, id uuid.UUID) (Call, Answerer, error) {
	if a.conns == nil {
		return Call{}, Answerer{}, ErrNotConfigured
	}
	c, err := a.store.Get(ctx, org, id)
	if err != nil {
		return Call{}, Answerer{}, err
	}
	if !c.Asked {
		return Call{}, Answerer{}, ErrNoCall
	}
	who, err := a.conns.store.Answerer(ctx, org, c.Bot)
	if err != nil {
		return Call{}, Answerer{}, err
	}
	return c, who, nil
}

// refusal asks every check of decision 9 again, and answers why the call
// is not to be handed over, or empty.
func (a *Asks) refusal(ctx context.Context, c Call) (Reason, error) {
	owner, err := a.store.Owner(ctx, c.Org, c.Bot)
	if err != nil {
		return "", err
	}
	refused, err := a.store.Refusal(ctx, c, owner)
	if err != nil || refused != "" {
		return refused, err
	}
	if c.Contents == nil {
		return ReasonConnectionGone, nil
	}
	forPerson, err := a.store.ForPerson(ctx, c.Org, c.Bot, c.Run)
	if err != nil {
		return "", err
	}
	record, err := a.conns.permitted(ctx, a.rules, asked{
		Org: c.Org, Bot: c.Bot, Owner: owner, Connection: c.Connection, Tool: c.Tool,
		Arguments: []byte(c.Contents.Arguments), ForPerson: forPerson, Askers: c.Askers,
	})
	switch {
	case errors.Is(err, ErrBotOff):
		return ReasonBotGone, nil
	case errors.Is(err, ErrBlocked):
		return ReasonBlocked, nil
	case errors.Is(err, ErrPersonOnly):
		return ReasonPersonOnly, nil
	case errors.Is(err, ErrNotGiven), errors.Is(err, ErrNotGivenThere), errors.Is(err, ErrReconnect), errors.Is(err, ErrNotFound):
		return ReasonConnectionGone, nil
	case err != nil:
		return "", err
	case record.Number != c.Number:
		return ReasonConnectionGone, nil
	}
	return "", nil
}

// hand makes the call of a row that was committed as handed over, and
// settles the row. It goes on where the request that began it is gone,
// and answers no error: once handed over, the row says what is known. work
// is the call's own.
func (a *Asks) hand(ctx context.Context, c Call, work Work) Call {
	// What was asked can be gone only where its sealed value would not
	// open: nothing is sent, and the row ends unclear.
	if c.Contents == nil {
		return c
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callWithin+keepWithin)
	defer cancel()
	answer, err := a.conns.callAs(ctx, c.Connection, c.Number, work, c.Tool, []byte(c.Contents.Arguments))
	c.State, c.Reason, c.Result = outcomeOf(answer, err)
	settled, err := a.store.Settle(ctx, c)
	if err == nil {
		var now Call
		if now, err = a.store.Get(ctx, c.Org, c.ID); err == nil {
			return now
		}
	}
	a.conns.logger.ErrorContext(ctx, "a connection call was not settled", slog.String("org", c.Org.String()),
		slog.String("call", c.ID.String()), slog.Bool("written", settled), slog.String("reason", reasonOf(err)))
	c.State, c.Reason, c.Result = CallHanding, "", Result{}
	return c
}

// outcomeOf is what a call's answer makes of its row.
func outcomeOf(answer Answer, err error) (CallState, Reason, Result) {
	result := Result{Words: answer.Words, Own: answer.Own}
	switch {
	case errors.Is(err, ErrReconnectNeeded):
		return CallFailed, ReasonReconnectNeeded, result
	case answer.Outcome == CallDone:
		result.Answer, result.Cut = cutAnswer(string(answer.Result))
		return CallDid, "", result
	case answer.Outcome == CallNeverHandedOver:
		return CallFailed, ReasonNotHanded, result
	case answer.Outcome == CallNeverRun && answer.TokenRefused:
		return CallFailed, ReasonReconnectNeeded, result
	case answer.Outcome == CallNeverRun:
		return CallFailed, ReasonRefused, result
	case answer.Words != "":
		return CallUnclear, ReasonServiceFailed, result
	}
	return CallUnclear, ReasonNoAnswer, result
}

// cutAnswer keeps maxAnswer bytes of s, to a whole character.
func cutAnswer(s string) (string, bool) {
	if len(s) <= maxAnswer {
		return s, false
	}
	n := maxAnswer
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// presses are what a state offers who answers (decision 7).
func presses(state CallState) []Press {
	switch state {
	case CallWaiting:
		return []Press{PressAllow, PressDeny}
	case CallFailed:
		return []Press{PressAllow, PressDeny, PressEnd}
	case CallUnclear:
		return []Press{PressSendAgain, PressEnd}
	default:
		return nil
	}
}

// show is c as person may see it, where who answers for the bot. names
// keeps the names read, so that a page reads each once.
func (a *Asks) show(ctx context.Context, c Call, person grn.GRN, who Answerer,
	names map[grn.GRN]string) (Shown, error) {
	out := Shown{Call: c, WaitsFor: who.Person, WaitsName: who.Name, Service: c.Provider}
	if p, ok := a.conns.providers[c.Provider]; ok {
		out.Service = p.DisplayName
	}
	if !c.AnsweredBy.IsZero() {
		name, read := names[c.AnsweredBy]
		if !read {
			var err error
			if name, err = a.store.Name(ctx, c.Org, c.AnsweredBy); err != nil {
				return Shown{}, err
			}
			names[c.AnsweredBy] = name
		}
		out.AnsweredName = name
	}
	// What the bot was answered is told to the bot alone.
	out.Result.Answer, out.Result.Cut = "", false
	if person != who.Person {
		out.Contents, out.Result = nil, Result{}
		return out, nil
	}
	if out.EndedAt.IsZero() {
		out.Presses = presses(c.State)
	}
	return out, nil
}

// Sweep ends what stood too long every until ctx is done. A failure is
// handed to warn and the sweep goes on.
func (a *Asks) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := a.store.Sweep(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
