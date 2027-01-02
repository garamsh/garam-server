package connection

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Marker raises the mark of a run that outside words are about to come
// into, which is committed before they go out (ADR-0477 decision 6).
type Marker interface {
	// Mark raises the mark of the run id, or answers an error, and then
	// nothing of the service's goes out.
	Mark(ctx context.Context, id string) error
}

// Calls is what a bot does with the calls of its connections. There is
// none without a Marker.
type Calls struct {
	*Asks
	marker Marker
}

// NewCalls answers the calls of bots over asks.
func NewCalls(asks *Asks, marker Marker) *Calls {
	return &Calls{Asks: asks, marker: marker}
}

// Request is a bot's request to call a tool.
type Request struct {
	Org, Bot   grn.GRN
	Run        uuid.UUID
	Connection string
	Tool       string
	// Arguments are a JSON object, of which every byte is sent.
	Arguments json.RawMessage
	Why       string
	// ID is the bot's own key of the call. That of Run itself is the key of
	// what the bot said last in it, which garam makes once the run ended.
	ID uuid.UUID
	// RefuseAsked refuses a call a person would be asked about, as
	// ErrWouldAsk: nothing is asked, recorded or told.
	RefuseAsked bool
}

// last reports whether r is what the bot said last in its run.
func (r Request) last() bool { return r.ID == r.Run }

// Make decides one call of a bot and does it, asks it or refuses it
// (ADR-0477 decisions 6 to 8). The same ID sent again by the same run
// answers the call as it stands and makes none. Once a call was handed
// over no error is answered.
func (c *Calls) Make(ctx context.Context, r Request) (Call, error) {
	if c.conns == nil {
		return Call{}, ErrNotConfigured
	}
	defer c.flying.begin()()
	run, err := c.store.Run(ctx, r.Org, r.Bot, r.Run, r.last())
	if err != nil {
		return Call{}, err
	}
	had, found, err := c.store.ByRequest(ctx, r.Org, r.Bot, r.ID)
	if err != nil {
		return Call{}, err
	}
	if found {
		return c.again(ctx, run, had, r)
	}
	owner, err := c.store.Owner(ctx, r.Org, r.Bot)
	if err != nil {
		return Call{}, err
	}
	for judged := 1; ; judged++ {
		out, err := c.judged(ctx, run, owner, r)
		if !errors.Is(err, ErrJudgedStale) || judged == judgements {
			return out, err
		}
		if run, err = c.store.Run(ctx, r.Org, r.Bot, r.Run, r.last()); err != nil {
			return Call{}, err
		}
	}
}

// judgements is how often a call is judged again where its bot is set
// otherwise meanwhile.
const judgements = 3

// judged decides one call as things stand and does what was decided.
func (c *Calls) judged(ctx context.Context, run CallRun, owner grn.GRN, r Request) (Call, error) {
	d, err := c.conns.decide(ctx, c.rules, c.store, asked{
		Org: r.Org, Bot: r.Bot, Owner: owner, Connection: r.Connection, Tool: r.Tool, Arguments: r.Arguments,
		ForPerson: run.ForPerson, Askers: run.Askers, RefuseAsked: r.RefuseAsked,
	})
	if errors.Is(err, ErrBlocked) || errors.Is(err, ErrPersonOnly) {
		return Call{}, c.refused(ctx, run, r, err)
	}
	if err != nil {
		return Call{}, err
	}
	call := Call{
		ID: uuid.New(), Org: r.Org, Bot: r.Bot, Connection: r.Connection, Provider: d.Record.Provider,
		Number: d.Record.Number, Tool: r.Tool, Run: run.ID, Turn: run.Turn, Request: r.ID, Askers: run.Askers,
		Revision: 1, ForPerson: run.ForPerson, Anyway: d.Anyway,
	}
	if d.Tool.Reads {
		return c.read(ctx, call, r.Arguments)
	}
	call.Contents = &Contents{Arguments: string(r.Arguments), Why: r.Why, Account: d.Record.Account, Key: make([]byte, 32)}
	if _, err := rand.Read(call.Contents.Key); err != nil {
		return Call{}, err
	}
	call.Digest = digest(call)
	call.State, call.Handovers = CallHanding, 1
	var answerer grn.GRN
	if d.Verdict == verdictAsk {
		call.State, call.Handovers, call.Asked, answerer = CallWaiting, 0, true, d.Answerer
	}
	// As at a press: the commit and what follows it do not end with the
	// request.
	if err := ctx.Err(); err != nil {
		return Call{}, err
	}
	kept, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
	defer cancel()
	row, made, err := c.store.Add(kept, call, answerer)
	if err != nil {
		return Call{}, err
	}
	if !made {
		return c.again(ctx, run, row, r)
	}
	if row.State == CallHanding {
		work := row.work()
		work.counted = d.Counted
		row = c.hand(ctx, row, work)
	}
	return c.answer(ctx, row), nil
}

// Read answers a call to the run that made it or that was begun for it,
// or ErrNoCall (ADR-0477 decisions 10 and 12).
func (c *Calls) Read(ctx context.Context, org, bot grn.GRN, run, id uuid.UUID) (Call, error) {
	if c.conns == nil {
		return Call{}, ErrNotConfigured
	}
	held, err := c.store.Run(ctx, org, bot, run, false)
	if err != nil {
		return Call{}, err
	}
	call, err := c.store.Get(ctx, org, id)
	if err != nil {
		return Call{}, err
	}
	of, err := c.ofRun(ctx, call, bot, held.ID)
	if err != nil {
		return Call{}, err
	}
	if !of {
		return Call{}, ErrNoCall
	}
	if call.Result.outside() {
		if err := c.marker.Mark(ctx, held.ID.String()); err != nil {
			return Call{}, err
		}
	}
	return forBot(call), nil
}

// read makes a call that only reads, which has the record of the audit
// alone.
func (c *Calls) read(ctx context.Context, call Call, arguments json.RawMessage) (Call, error) {
	answer, err := c.conns.callAs(ctx, call.Connection, call.Number, call.work(), call.Tool, arguments)
	if answer.Outcome == CallNeverHandedOver && err != nil {
		return Call{}, err
	}
	call.Reads = true
	call.State, call.Reason, call.Result = outcomeOf(answer, err)
	if err := c.store.Read(context.WithoutCancel(ctx), call); err != nil {
		c.conns.logger.ErrorContext(ctx, "a connection read was not recorded", slog.String("org", call.Org.String()),
			slog.String("call", call.ID.String()), slog.String("reason", reasonOf(err)))
		return Call{}, err
	}
	return c.answer(ctx, call), nil
}

// refusals names the space of the ids of refused calls.
var refusals = uuid.MustParse("6f1c7a52-9d0e-4b8a-a3f4-2c5d8e917b46")

// refused records a call that a rule or the want of a person refuses,
// and answers the refusal. It counts among the bot's calls a minute,
// past which nothing is recorded. The same request sent again has one
// record.
func (c *Calls) refused(ctx context.Context, run CallRun, r Request, refusal error) error {
	if err := c.conns.countCall(r.Org, r.Connection, r.Bot); err != nil {
		return err
	}
	kept, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
	defer cancel()
	// Whether the tool reads is taken from the list as held: a refused
	// call reaches no service.
	list, err := c.conns.store.ToolList(kept, r.Org, r.Connection)
	if err != nil {
		return err
	}
	tool, _ := toolNamed(list.Tools, r.Tool)
	reason := ReasonBlocked
	if errors.Is(refusal, ErrPersonOnly) {
		reason = ReasonPersonOnly
	}
	call := Call{
		ID:  uuid.NewSHA1(refusals, []byte(r.Bot.String()+" "+r.ID.String())),
		Org: r.Org, Bot: r.Bot, Connection: r.Connection, Tool: r.Tool, Run: run.ID,
		Reads: tool.Reads, State: CallDenied, Reason: reason,
	}
	if err := c.store.Refused(kept, call); err != nil {
		c.conns.logger.ErrorContext(ctx, "a refused connection call was not recorded",
			slog.String("org", r.Org.String()), slog.String("reason", reasonOf(err)))
		return err
	}
	return refusal
}

// ofRun reports whether the run of bot made the call or was begun for it.
func (c *Calls) ofRun(ctx context.Context, call Call, bot grn.GRN, run uuid.UUID) (bool, error) {
	if call.Bot != bot {
		return false, nil
	}
	if call.Run == run {
		return true, nil
	}
	return c.store.RunBegunFor(ctx, run, call.ID)
}

// again answers a call that was sent once more.
func (c *Calls) again(ctx context.Context, run CallRun, had Call, r Request) (Call, error) {
	of, err := c.ofRun(ctx, had, r.Bot, run.ID)
	if err != nil {
		return Call{}, err
	}
	if !of || !sameRequest(had, r.Connection, r.Tool, r.Arguments) {
		return Call{}, ErrRequestReused
	}
	// The run that asks now is the one that reads the service's words.
	had.Run = run.ID
	return c.answer(ctx, had), nil
}

// answer is what goes back to the bot. The service's words go only once
// the run bears the mark: where it cannot be raised they stay, and the
// call is answered by its state alone.
func (c *Calls) answer(ctx context.Context, call Call) Call {
	out := forBot(call)
	if !out.Result.outside() {
		return out
	}
	if err := c.marker.Mark(ctx, call.Run.String()); err != nil {
		c.conns.logger.WarnContext(ctx, "a run was not marked, so it is not told what a service answered",
			slog.String("org", call.Org.String()), slog.String("call", call.ID.String()),
			slog.String("reason", reasonOf(err)))
		out.Result = Result{}
	}
	return out
}

// forBot is a call without what a bot is not told.
func forBot(call Call) Call {
	call.Contents = nil
	return call
}
