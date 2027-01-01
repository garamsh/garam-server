package asking_test

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
)

const slug = "acme"

var (
	theBot = grn.New(slug, registration.ServiceType, "parcels")
	ada    = grn.New("root", "user", "ada")
	bob    = grn.New("root", "user", "bob")
	page   = grn.New(slug, "document", "p1")
)

// askers answers what is read of who asked.
type askers struct {
	asked []botrun.Asker
	err   error
	reads int
}

func (a *askers) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	a.reads++
	return a.asked, a.err
}

// persons are people who asked, each named.
func persons(who ...grn.GRN) *askers {
	a := &askers{}
	for _, g := range who {
		a.asked = append(a.asked, botrun.Asker{Who: g.String(), Subject: g.String()})
	}
	return a
}

// policy allows whatever names no party or resource it refuses, and keeps
// what it was asked.
type policy struct {
	refused grn.GRN
	also    map[grn.GRN]bool
	mu      sync.Mutex
	asked   []policydecision.Question
	alone   []policydecision.Question
	calls   []int
}

func (p *policy) decide(q policydecision.Question) policydecision.Decision {
	p.asked = append(p.asked, q)
	return policydecision.Decision{
		Allowed: (p.refused.IsZero() || q.Subject != p.refused && q.Actor != p.refused) && !p.also[q.Resource],
	}
}

func (p *policy) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls, p.alone = append(p.calls, 1), append(p.alone, q)
	return p.decide(q), nil
}

func (p *policy) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, len(qs))
	out := make([]policydecision.Decision, len(qs))
	for i, q := range qs {
		out[i] = p.decide(q)
	}
	return out, nil
}

func entered(t *testing.T, kind botrun.Kind, who *askers) context.Context {
	t.Helper()
	ctx := asking.With(t.Context())
	require.NoError(t, asking.Resolver{Runs: who}.Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: kind}))
	return ctx
}

func botAsks(action string) policydecision.Question {
	return policydecision.Question{Subject: ada, Actor: theBot, Action: action, Resource: page}
}

func allowed(t *testing.T, s policydecision.Service, ctx context.Context, q policydecision.Question) bool {
	t.Helper()
	one, err := s.Evaluate(ctx, q)
	require.NoError(t, err)
	many, err := s.Evaluations(ctx, []policydecision.Question{q})
	require.NoError(t, err)
	require.Len(t, many, 1)
	require.Equal(t, one.Allowed, many[0].Allowed, "asked alone and together")
	return one.Allowed
}

var byThemselves = []botrun.Kind{botrun.KindGiven, botrun.KindAutomation, botrun.KindWait, "a-kind-added-later"}

func TestService_ARunThatGoesByItselfIsAllowedWhatEveryAskerIs(t *testing.T) {
	for _, kind := range byThemselves {
		p := &policy{refused: bob}
		s := asking.Service(p)
		assert.True(t, allowed(t, s, entered(t, kind, persons(ada)), botAsks("iam:document.read")), "%s", kind)
		assert.False(t, allowed(t, s, entered(t, kind, persons(ada, bob)), botAsks("iam:document.read")), "%s", kind)
		// A question of the bot with no actor is the bot's too.
		assert.False(t, allowed(t, s, entered(t, kind, persons(bob)),
			policydecision.Question{Subject: theBot, Action: "iam:document.read", Resource: page}), "%s", kind)
	}
}

// What one who asked is asked about is no refusal of theirs to keep.
func TestService_AsksOfWhoAskedWithoutRecordingARefusal(t *testing.T) {
	p := &policy{refused: bob}
	assert.False(t, allowed(t, asking.Service(p), entered(t, botrun.KindGiven, persons(bob)), botAsks("iam:document.write")))
	for _, q := range p.asked {
		assert.Equal(t, q.Subject == bob, q.Probe, "%+v", q)
	}
}

func TestService_AChatTurnsAskersBoundWhatManagesAlone(t *testing.T) {
	p := &policy{refused: bob}
	s := asking.Service(p)
	who := persons(bob)
	ctx := entered(t, botrun.KindChat, who)
	assert.True(t, allowed(t, s, ctx, botAsks("iam:document.read")))
	assert.Zero(t, who.reads, "nothing bounds yet")

	require.NoError(t, asking.Manages(ctx))
	assert.False(t, allowed(t, s, ctx, botAsks("iam:policy.write")))
	assert.Equal(t, []grn.GRN{bob}, asking.Askers(ctx))
	assert.Equal(t, 1, who.reads)

	// One known to manage before the token is accepted is read then.
	early := asking.With(t.Context())
	require.NoError(t, asking.Manages(early))
	require.NoError(t, asking.Resolver{Runs: persons(bob)}.Enter(early, theBot, botrun.Standing{ID: "r", Kind: botrun.KindChat}))
	assert.False(t, allowed(t, s, early, botAsks("iam:policy.write")))
}

func TestService_AnOwnersTurnAsksWhoeverElseAsked(t *testing.T) {
	own := []botrun.Asker{{Who: ada.String(), Subject: ada.String(), Owns: true}, {Who: theBot.String()}}
	for _, who := range []*askers{persons(), {asked: own}} {
		p := &policy{refused: bob}
		assert.True(t, allowed(t, asking.Service(p), entered(t, botrun.KindOwner, who), botAsks("iam:document.read")))
		assert.Len(t, p.asked, 2, "the bot's question alone")
	}
	with := &askers{asked: append(persons(bob).asked, own...)}
	ctx := entered(t, botrun.KindOwner, with)
	assert.False(t, allowed(t, asking.Service(&policy{refused: bob}), ctx, botAsks("iam:document.read")))
}

func TestEnter_RefusesWhoCannotAllBeNamed(t *testing.T) {
	other := grn.New(slug, registration.ServiceType, "other")
	unnamed := botrun.Asker{Who: other.String()}
	for name, who := range map[string][]botrun.Asker{
		"nobody":           nil,
		"one not named":    append(persons(ada).asked, unnamed),
		"the bot alone":    {{Who: theBot.String(), Subject: ada.String(), Actor: theBot.String()}},
		"a name that errs": {{Who: "ada", Subject: "ada"}},
	} {
		for _, kind := range byThemselves {
			err := asking.Resolver{Runs: &askers{asked: who}}.
				Enter(asking.With(t.Context()), theBot, botrun.Standing{ID: "r", Kind: kind})
			assert.True(t, errorx.IsKind(err, errorx.KindPermissionDenied), "%s %s: %v", name, kind, err)
		}
		// A chat turn goes on, and manages nothing.
		ctx := entered(t, botrun.KindChat, &askers{asked: who})
		require.NoError(t, asking.Manages(ctx))
		assert.False(t, allowed(t, asking.Service(&policy{}), ctx, botAsks("iam:policy.write")), name)
	}
	// So does an owner's turn that somebody unnamed is in.
	err := asking.Resolver{Runs: &askers{asked: []botrun.Asker{unnamed}}}.
		Enter(asking.With(t.Context()), theBot, botrun.Standing{ID: "r", Kind: botrun.KindOwner})
	assert.True(t, errorx.IsKind(err, errorx.KindPermissionDenied), "%v", err)
}

func TestEnter_AnswersWhatTheStoreFailedWith(t *testing.T) {
	broken := errorx.New(errorx.KindUnavailable, "no store")
	for _, kind := range []botrun.Kind{botrun.KindGiven, botrun.KindOwner} {
		err := asking.Resolver{Runs: &askers{err: broken}}.
			Enter(asking.With(t.Context()), theBot, botrun.Standing{ID: "r", Kind: kind})
		assert.ErrorIs(t, err, broken, "%s", kind)
	}
	ctx := entered(t, botrun.KindChat, &askers{err: broken})
	assert.ErrorIs(t, asking.Manages(ctx), broken)
	// What could not be read bounds as nobody.
	assert.False(t, allowed(t, asking.Service(&policy{}), ctx, botAsks("iam:policy.write")))
}

func TestService_ABotThatAskedIsAskedWithItsOwner(t *testing.T) {
	other := grn.New(slug, registration.ServiceType, "other")
	who := &askers{asked: []botrun.Asker{{Who: other.String(), Subject: bob.String(), Actor: other.String()}}}
	p := &policy{}
	require.True(t, allowed(t, asking.Service(p), entered(t, botrun.KindGiven, who), botAsks("iam:document.read")))
	assert.Contains(t, p.asked, policydecision.Question{
		Subject: bob, Actor: other, Action: "iam:document.read", Resource: page, Probe: true,
	})
}

func TestService_AToolCallIsTheBotsOwnQuestion(t *testing.T) {
	ctx := entered(t, botrun.KindGiven, persons(bob))
	assert.True(t, allowed(t, asking.Service(&policy{refused: bob}), ctx, botAsks("iam:bot.tool-call")))
}

func twenty() (*askers, []grn.GRN) {
	who := make([]grn.GRN, botrun.MaxAskers)
	for i := range who {
		who[i] = grn.New("root", "user", "asked-"+strconv.Itoa(i))
	}
	return persons(who...), who
}

func pages(n int) []policydecision.Question {
	list := make([]policydecision.Question, n)
	for i := range list {
		list[i] = policydecision.Question{
			Subject: theBot, Action: "iam:document.read", Resource: grn.New(slug, "document", strconv.Itoa(i)),
		}
	}
	return list
}

// Which answers are refused is kept through the calls the questions are
// cut into, and a question the bot is refused asks nobody else.
func TestService_KeepsEachAnswerWithItsQuestion(t *testing.T) {
	who, _ := twenty()
	p := &policy{also: map[grn.GRN]bool{}}
	list := pages(200)
	for i := range list {
		// The bot itself is refused every third.
		p.also[list[i].Resource] = i%3 == 0
	}
	// Wrapping what is wrapped already asks no asker twice.
	s := asking.Service(asking.Service(p))

	got, err := s.Evaluations(entered(t, botrun.KindGiven, who), list)
	require.NoError(t, err)
	require.Len(t, got, 200)
	for i := range got {
		assert.Equal(t, i%3 != 0, got[i].Allowed, "question %d", i)
	}
	// 200 of the bot's, then 133 allowed of 20 each in calls of 1,000.
	slices.Sort(p.calls)
	assert.Equal(t, []int{200, 660, 1000, 1000}, p.calls)
}

// refusing refuses one asker of one resource.
type refusing struct {
	policy
	who, of grn.GRN
}

func (r *refusing) Evaluations(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out, err := r.policy.Evaluations(ctx, qs)
	for i, q := range qs {
		if q.Subject == r.who && q.Resource == r.of {
			out[i] = policydecision.Decision{}
		}
	}
	return out, err
}

func TestService_OneRefusalAtACallsEndRefusesItsQuestionAlone(t *testing.T) {
	who, named := twenty()
	list := pages(120)
	// Question 50's askers are the first of the second call.
	for _, at := range []int{0, 49, 50, 119} {
		for _, asker := range []grn.GRN{named[0], named[19]} {
			p := &refusing{who: asker, of: list[at].Resource}
			got, err := asking.Service(p).Evaluations(entered(t, botrun.KindGiven, who), list)
			require.NoError(t, err)
			for i := range got {
				assert.Equal(t, i != at, got[i].Allowed, "refused %d, question %d", at, i)
			}
		}
	}
}

// A call of many says nothing of what was asked before an action was
// divided, so a question of one goes alone.
func TestService_AsksADividedActionAlone(t *testing.T) {
	p := &policy{}
	q := botAsks("iam:group.create")
	q.AskedBefore = "iam:org.update"
	_, err := asking.Service(p).Evaluate(entered(t, botrun.KindGiven, persons(bob)), q)
	require.NoError(t, err)
	require.Len(t, p.alone, 2)
	assert.Equal(t, bob, p.alone[1].Subject)
	assert.Equal(t, "iam:org.update", p.alone[1].AskedBefore)
}

func TestEnter_ARequestWithNoPlaceForItsRunIsRefused(t *testing.T) {
	err := asking.Resolver{}.Enter(t.Context(), theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven})
	assert.Error(t, err)
}

// TestService_ABotsOwnMemoryIsNotAskedOfWhoAsked holds ADR-0475 decision
// 6's exception to the memory alone: the route's action on the
// organization and the pages in it, and nothing else the request asks.
func TestService_ABotsOwnMemoryIsNotAskedOfWhoAsked(t *testing.T) {
	const read, write = "iam:document.read", "iam:document.write"
	acme := grn.Org(slug)
	other := grn.New(slug, "document", "p2")
	inner := &policy{refused: bob}
	s := asking.Service(inner)
	q := func(action string, on grn.GRN) policydecision.Question {
		asked := botAsks(action)
		asked.Resource = on
		return asked
	}
	for bot, mine := range map[grn.GRN]bool{theBot: true, grn.New(slug, registration.ServiceType, "post"): false} {
		ctx := entered(t, botrun.KindGiven, persons(bob))
		asking.Remembering(ctx, asking.Memory{Bot: bot, Org: acme, Action: read,
			Holds: func(_ context.Context, on grn.GRN) (bool, error) { return on == page, nil }})
		assert.Equal(t, mine, allowed(t, s, ctx, q(read, acme)))
		assert.Equal(t, mine, allowed(t, s, ctx, q(write, page)))
		assert.False(t, allowed(t, s, ctx, q(write, acme)), "another action on the organization")
		assert.False(t, allowed(t, s, ctx, q(read, other)), "a page outside the memory")
	}
}
