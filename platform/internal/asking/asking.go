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

	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// toolCall is the action whose question is the bot's own: what a
// connector reaches is not bounded by who asked (garam ADR-0481
// decision 10).
const toolCall = "iam:bot.tool-call"

// most is how many questions one call to the policy service carries.
const most = 1000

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
	// nobody is a run whose askers cannot all be named, which is allowed
	// nothing they would bound.
	nobody bool
}

// request is what is known of one request.
type request struct {
	run     *run
	manages bool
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
func Manages(ctx context.Context) {
	if at := of(ctx); at != nil {
		at.manages = true
	}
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
func others(ctx context.Context, q policydecision.Question) (qs []policydecision.Question, ok bool) {
	at := bounding(ctx)
	if at == nil || q.Action == toolCall || q.Actor != at.bot && (!q.Actor.IsZero() || q.Subject != at.bot) {
		return nil, true
	}
	if at.nobody {
		return nil, false
	}
	for _, p := range at.parties {
		if p.subject == q.Subject && p.actor == q.Actor {
			continue
		}
		c := q
		c.Subject, c.Actor = p.subject, p.actor
		qs = append(qs, c)
	}
	return qs, true
}

// Evaluate asks q, and of who asked in one more call where q is allowed.
func (s service) Evaluate(ctx context.Context, q policydecision.Question) (policydecision.Decision, error) {
	d, err := s.inner.Evaluate(ctx, q)
	if err != nil || !d.Allowed {
		return d, err
	}
	qs, ok := others(ctx, q)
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

// Evaluations asks the questions and those of who asked together.
func (s service) Evaluations(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	if bounding(ctx) == nil {
		return s.inner.Evaluations(ctx, qs)
	}
	var all []policydecision.Question
	ends, named := make([]int, len(qs)), make([]bool, len(qs))
	for i, q := range qs {
		more, ok := others(ctx, q)
		all = append(append(all, q), more...)
		ends[i], named[i] = len(all), ok
	}
	answers, err := s.ask(ctx, all)
	if err != nil {
		return nil, err
	}
	out, start := make([]policydecision.Decision, len(qs)), 0
	for i, end := range ends {
		out[i] = answers[start]
		if out[i].Allowed && (!named[i] || slices.ContainsFunc(answers[start+1:end], denied)) {
			out[i] = policydecision.Decision{}
		}
		start = end
	}
	return out, nil
}

// ask puts qs in as few calls as the service takes.
func (s service) ask(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	if len(qs) <= most {
		return s.inner.Evaluations(ctx, qs)
	}
	out := make([]policydecision.Decision, 0, len(qs))
	for part := range slices.Chunk(qs, most) {
		answers, err := s.inner.Evaluations(ctx, part)
		if err != nil {
			return nil, err
		}
		if len(answers) != len(part) {
			return nil, errorx.New(errorx.KindInternal, "the policy service did not answer every question")
		}
		out = append(out, answers...)
	}
	return out, nil
}

// Held gives each request of next a place for its run.
func Held(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(With(r.Context())))
	})
}
