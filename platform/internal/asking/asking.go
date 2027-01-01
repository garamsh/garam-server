// Package asking puts every policy question about a bot at work in a run
// to who asked in that run too (ADR-0475 decision 6).
//
// A request carries the run in its context ([With], [Resolver.Enter]),
// and the client every question goes through asks of each who asked
// ([Service]), so no caller of the policy service does it itself.
package asking

import (
	"context"
	"net/http"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"golang.org/x/sync/errgroup"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// toolCall is the action whose question is the bot's own: what a
// connector reaches is not bounded by who asked (garam ADR-0481
// decision 10).
const toolCall = "iam:bot.tool-call"

const (
	// most is how many questions one call to the policy service carries.
	most = 1000
	// atOnce is how many calls of one list are out at a time.
	atOnce = 4
)

// party is one who asked, as the policy service is asked about them.
type party struct{ subject, actor grn.GRN }

// run is who asked in the run a request is made in.
type run struct {
	bot grn.GRN
	// byItself is a run nobody wrote the turn of, whose askers bound
	// every action. Those of a chat turn bound what manages an
	// organization alone.
	byItself bool
	parties  []party
	// task is the one the run is on, empty for none.
	task string
	// outsider is that somebody beside the bot and its owner asked, or may
	// have.
	outsider bool
	// nobody is a run whose askers cannot all be named, which is allowed
	// nothing they would bound.
	nobody bool
	// read names the askers of a run whose are not read yet.
	read func(context.Context) error
}

func (r *run) load(ctx context.Context) error {
	if r.read == nil {
		return nil
	}
	if err := r.read(ctx); err != nil {
		return err
	}
	r.read = nil
	return nil
}

// request is what is known of one request.
type request struct {
	run     *run
	manages bool
	memory  *Memory
}

// Memory is a bot's own memory as one request reaches it. What is asked
// of it is the bot's and its owner's alone (garam ADR-0475 decision 6),
// so it is not put to who asked in the run: the organization's question
// of Action, and each question about a page Holds answers for. Whatever
// else the request asks, as of a page a body links to, is.
type Memory struct {
	Bot, Org grn.GRN
	Action   string
	// Holds reports whether the page is in the memory.
	Holds func(ctx context.Context, page grn.GRN) (bool, error)
}

// Remembering says that the request is of m.
func Remembering(ctx context.Context, m Memory) {
	if at := of(ctx); at != nil {
		at.memory = &m
	}
}

// remembered reports whether q, of a run of bot, is of the memory the
// request is of.
func remembered(ctx context.Context, bot grn.GRN, q policydecision.Question) (bool, error) {
	m := of(ctx).memory
	if m == nil || m.Bot != bot {
		return false, nil
	}
	if q.Resource == m.Org {
		return q.Action == m.Action, nil
	}
	return m.Holds(ctx, q.Resource)
}

type key struct{}

// With gives a request a place for the run it is made in.
func With(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, &request{})
}

func of(ctx context.Context) *request {
	at, _ := ctx.Value(key{}).(*request)
	return at
}

// bounding is the run whose askers bound the request, nil where none do.
func bounding(ctx context.Context) *run {
	at := of(ctx)
	if at == nil || at.run == nil || !at.run.byItself && !at.manages {
		return nil
	}
	return at.run
}

// Manages says that the request manages an organization.
func Manages(ctx context.Context) error {
	at := of(ctx)
	if at == nil {
		return nil
	}
	at.manages = true
	if at.run == nil {
		return nil
	}
	return at.run.load(ctx)
}

// Askers are who asked for the request beside its caller, with the owner
// of each bot among them, where they bound it.
func Askers(ctx context.Context) []grn.GRN {
	at := bounding(ctx)
	if at == nil {
		return nil
	}
	var who []grn.GRN
	for _, p := range at.parties {
		for _, g := range []grn.GRN{p.subject, p.actor} {
			if !g.IsZero() && !slices.Contains(who, g) {
				who = append(who, g)
			}
		}
	}
	return who
}

// Bound is who a run's request is bounded by where no question to the
// policy service decides: a task's party rule and the bot's own things.
type Bound struct {
	// Askers are as [Askers] answers them, none where they cannot all be
	// named.
	Askers []string
	// Task is the one the run is on, empty for none. It and what is on it
	// are the bot's to read without asking who asked.
	Task string
	// Outsider is that somebody beside the bot and its owner asked, or may
	// have: what is the bot's own is not theirs.
	Outsider bool
}

// Among reports whether each who asked is among people. Nobody is where
// they cannot all be named.
func (b Bound) Among(people []string) bool {
	return len(b.Askers) > 0 && !slices.ContainsFunc(b.Askers, func(a string) bool { return !slices.Contains(people, a) })
}

// Bounded is the bound of the request, and whether it has one.
func Bounded(ctx context.Context) (Bound, bool) {
	at := bounding(ctx)
	if at == nil {
		return Bound{}, false
	}
	b := Bound{Task: at.task, Outsider: at.nobody || at.outsider}
	for _, g := range Askers(ctx) {
		b.Askers = append(b.Askers, g.String())
	}
	return b, true
}

// Service is inner with each question about a bot at work in a run asked
// of who asked in it too. It is allowed only where all of them are.
func Service(inner policydecision.Service) policydecision.Service {
	if _, ok := inner.(service); ok || inner == nil {
		return inner
	}
	return service{inner}
}

type service struct{ inner policydecision.Service }

// others is q put to each who asked beside q's own parties. ok is false
// where who asked cannot be named.
func others(ctx context.Context, q policydecision.Question) (qs []policydecision.Question, ok bool, err error) {
	at := bounding(ctx)
	if at == nil || q.Action == toolCall || q.Actor != at.bot && (!q.Actor.IsZero() || q.Subject != at.bot) {
		return nil, true, nil
	}
	if own, err := remembered(ctx, at.bot, q); own || err != nil {
		return nil, true, err
	}
	if at.nobody {
		return nil, false, nil
	}
	for _, p := range at.parties {
		if p.subject == q.Subject && p.actor == q.Actor {
			continue
		}
		c := q
		c.Subject, c.Actor = p.subject, p.actor
		// What the bot tried is no refusal of theirs to keep.
		c.Probe = true
		qs = append(qs, c)
	}
	return qs, true, nil
}

// Evaluate asks q, and of who asked in one more call where q is allowed.
func (s service) Evaluate(ctx context.Context, q policydecision.Question) (policydecision.Decision, error) {
	d, err := s.inner.Evaluate(ctx, q)
	if err != nil || !d.Allowed {
		return d, err
	}
	qs, ok, err := others(ctx, q)
	if err != nil {
		return policydecision.Decision{}, err
	}
	if !ok {
		return policydecision.Decision{}, nil
	}
	if len(qs) == 0 {
		return d, nil
	}
	answers, err := s.ask(ctx, qs)
	if err != nil {
		return policydecision.Decision{}, err
	}
	if slices.ContainsFunc(answers, denied) {
		return policydecision.Decision{}, nil
	}
	return d, nil
}

func denied(d policydecision.Decision) bool { return !d.Allowed }

// Evaluations asks the questions, and then of who asked those that were
// allowed.
func (s service) Evaluations(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	if bounding(ctx) == nil {
		return s.inner.Evaluations(ctx, qs)
	}
	out, err := s.ask(ctx, qs)
	if err != nil {
		return nil, err
	}
	var all []policydecision.Question
	var of []int
	for i, q := range qs {
		if !out[i].Allowed {
			continue
		}
		more, ok, err := others(ctx, q)
		if err != nil {
			return nil, err
		}
		if !ok {
			out[i] = policydecision.Decision{}
			continue
		}
		for _, m := range more {
			all, of = append(all, m), append(of, i)
		}
	}
	answers, err := s.ask(ctx, all)
	if err != nil {
		return nil, err
	}
	for j, d := range answers {
		if !d.Allowed {
			out[of[j]] = policydecision.Decision{}
		}
	}
	return out, nil
}

// ask puts qs in as few calls as the service takes, atOnce of them at a
// time. One of a divided action goes alone, since a call of many does not
// say what was asked before the division (ADR-0473 decision 18).
func (s service) ask(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out := make([]policydecision.Decision, len(qs))
	calls, ctx := errgroup.WithContext(ctx)
	calls.SetLimit(atOnce)
	var plain []int
	for i, q := range qs {
		if q.AskedBefore == "" {
			plain = append(plain, i)
			continue
		}
		calls.Go(func() error {
			d, err := s.inner.Evaluate(ctx, q)
			out[i] = d
			return err
		})
	}
	for part := range slices.Chunk(plain, most) {
		calls.Go(func() error {
			asked := make([]policydecision.Question, len(part))
			for j, i := range part {
				asked[j] = qs[i]
			}
			answers, err := s.inner.Evaluations(ctx, asked)
			if err != nil {
				return err
			}
			if len(answers) != len(asked) {
				return errorx.New(errorx.KindInternal, "the policy service did not answer every question")
			}
			for j, i := range part {
				out[i] = answers[j]
			}
			return nil
		})
	}
	return out, calls.Wait()
}

// Held gives each request of next a place for its run.
func Held(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(With(r.Context())))
	})
}
