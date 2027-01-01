package asking_test

import (
	"context"
	"testing"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/org"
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

type askers []string

func (a askers) Askers(context.Context, string) ([]string, error) { return a, nil }

// members are the people of the organization, true for one suspended.
type members map[grn.GRN]bool

func (m members) GetMember(_ context.Context, _, who grn.GRN) (*org.Membership, error) {
	suspended, ok := m[who]
	if !ok {
		return nil, errorx.New(errorx.KindNotFound, "no member")
	}
	at := &org.Membership{}
	if suspended {
		now := time.Now()
		at.SuspendedAt = &now
	}
	return at, nil
}

type registrations map[grn.GRN]registration.Bot

func (r registrations) Get(_ context.Context, g grn.GRN) (*registration.Bot, error) {
	held, ok := r[g]
	if !ok {
		return nil, errorx.New(errorx.KindNotFound, "no registration")
	}
	return &held, nil
}

// policy allows whatever refused does not name as a party, and keeps how
// many questions each call carried.
type policy struct {
	refused grn.GRN
	asked   []policydecision.Question
	calls   []int
}

func (p *policy) decide(q policydecision.Question) policydecision.Decision {
	p.asked = append(p.asked, q)
	return policydecision.Decision{Allowed: q.Subject != p.refused && q.Actor != p.refused}
}

func (p *policy) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	p.calls = append(p.calls, 1)
	return p.decide(q), nil
}

func (p *policy) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	p.calls = append(p.calls, len(qs))
	out := make([]policydecision.Decision, len(qs))
	for i, q := range qs {
		out[i] = p.decide(q)
	}
	return out, nil
}

func entered(t *testing.T, kind botrun.Kind, who askers) context.Context {
	t.Helper()
	ctx := asking.With(t.Context())
	require.NoError(t, asking.Resolver{Runs: who, Members: members{ada: false, bob: false}, Bots: registrations{}}.
		Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: kind}))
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

func TestService_ARunThatGoesByItselfIsAllowedWhatEveryAskerIs(t *testing.T) {
	for _, kind := range []botrun.Kind{botrun.KindGiven, botrun.KindAutomation, botrun.KindWait, "a-kind-added-later"} {
		p := &policy{refused: bob}
		s := asking.Service(p)
		assert.True(t, allowed(t, s, entered(t, kind, askers{ada.String()}), botAsks("iam:document.read")), "%s", kind)
		assert.False(t, allowed(t, s, entered(t, kind, askers{ada.String(), bob.String()}), botAsks("iam:document.read")), "%s", kind)
		// A question of the bot with no actor is the bot's too.
		assert.False(t, allowed(t, s, entered(t, kind, askers{bob.String()}),
			policydecision.Question{Subject: theBot, Action: "iam:document.read", Resource: page}), "%s", kind)
	}
}

func TestService_AChatTurnsAskersBoundWhatManagesAlone(t *testing.T) {
	p := &policy{refused: bob}
	s := asking.Service(p)
	ctx := entered(t, botrun.KindChat, askers{bob.String()})
	assert.True(t, allowed(t, s, ctx, botAsks("iam:document.read")))

	asking.Manages(ctx)
	assert.False(t, allowed(t, s, ctx, botAsks("iam:policy.write")))
	assert.Equal(t, []grn.GRN{bob}, asking.Askers(ctx))
}

func TestService_AnOwnersTurnAsksNobodyElse(t *testing.T) {
	p := &policy{refused: bob}
	ctx := entered(t, botrun.KindOwner, askers{bob.String()})
	asking.Manages(ctx)
	assert.True(t, allowed(t, asking.Service(p), ctx, botAsks("iam:document.read")))
}

func TestService_WhoCannotBeNamedLeavesNothingAllowed(t *testing.T) {
	gone := grn.New("root", "user", "gone")
	suspended := grn.New("root", "user", "sue")
	theirs := grn.New(slug, registration.ServiceType, "theirs")
	for name, who := range map[string]askers{
		"nobody":                   {},
		"one who left":             {ada.String(), gone.String()},
		"one suspended":            {ada.String(), suspended.String()},
		"a bot of one who left":    {theirs.String()},
		"a name that is no GRN":    {"ada"},
		"neither person nor a bot": {page.String()},
	} {
		ctx := asking.With(t.Context())
		require.NoError(t, asking.Resolver{
			Runs: who, Members: members{ada: false, suspended: true},
			Bots: registrations{theirs: {Owner: gone, State: registration.StateActive}},
		}.Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven}))
		assert.False(t, allowed(t, asking.Service(&policy{}), ctx, botAsks("iam:document.read")), name)
	}
}

func TestService_ABotThatAskedIsAskedWithItsOwner(t *testing.T) {
	other := grn.New(slug, registration.ServiceType, "other")
	ctx := asking.With(t.Context())
	require.NoError(t, asking.Resolver{
		Runs: askers{other.String(), theBot.String()}, Members: members{bob: false},
		Bots: registrations{other: {Owner: bob, State: registration.StateActive}},
	}.Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven}))
	p := &policy{}
	require.True(t, allowed(t, asking.Service(p), ctx, botAsks("iam:document.read")))
	assert.Contains(t, p.asked, policydecision.Question{Subject: bob, Actor: other, Action: "iam:document.read", Resource: page})
}

func TestService_AToolCallIsTheBotsOwnQuestion(t *testing.T) {
	ctx := entered(t, botrun.KindGiven, askers{bob.String()})
	assert.True(t, allowed(t, asking.Service(&policy{refused: bob}), ctx, botAsks("iam:bot.tool-call")))
}

func TestService_AsksInCallsTheServiceTakesAndOnce(t *testing.T) {
	who := make(askers, botrun.MaxAskers)
	held := members{}
	for i := range who {
		g := grn.New("root", "user", string(rune('a'+i)))
		who[i], held[g] = g.String(), false
	}
	ctx := asking.With(t.Context())
	require.NoError(t, asking.Resolver{Runs: who, Members: held}.
		Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven}))
	p := &policy{}
	// Wrapping what is wrapped already asks no asker twice.
	s := asking.Service(asking.Service(p))
	list := make([]policydecision.Question, 100)
	for i := range list {
		list[i] = botAsks("iam:document.read")
		list[i].Subject = theBot
		list[i].Actor = grn.GRN{}
	}
	got, err := s.Evaluations(ctx, list)
	require.NoError(t, err)
	assert.Len(t, got, 100)
	assert.Equal(t, []int{1000, 1000, 100}, p.calls)
}

func TestEnter_ARequestWithNoPlaceForItsRunIsRefused(t *testing.T) {
	err := asking.Resolver{}.Enter(t.Context(), theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven})
	assert.Error(t, err)
}
