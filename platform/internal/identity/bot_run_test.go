package identity_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// runs are the runs that stand, each by its ID, and the places that name
// theirs.
type runs struct {
	botrun.Runs
	standing map[string]run
	names    map[botrun.Place]bool
}

type run struct {
	bot  grn.GRN
	at   botrun.Place
	kind botrun.Kind
}

func (r *runs) Standing(_ context.Context, id string, bot grn.GRN, at botrun.Place) (botrun.Standing, error) {
	held, ok := r.standing[id]
	if !ok || held.bot != bot || held.at != at {
		return botrun.Standing{}, botrun.ErrOver
	}
	return botrun.Standing{ID: id, Kind: held.kind}, nil
}

func (r *runs) Names(_ context.Context, at botrun.Place) (bool, error) { return r.names[at], nil }

func (r *runs) Named(_ context.Context, at botrun.Place) error {
	r.names[at] = true
	return nil
}

var (
	onCluster = botrun.Place{Instance: instance}
	onDesktop = botrun.Place{Session: "sid-cli"}
)

// Asked names one person.
func (r *runs) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	return []botrun.Asker{{Who: "grn:root/iam/user/ada", Subject: "grn:root/iam/user/ada"}}, nil
}

func someRuns() *runs {
	return &runs{names: map[botrun.Place]bool{}, standing: map[string]run{
		"chat":       {orgBot, onCluster, botrun.KindChat},
		"given":      {orgBot, onCluster, botrun.KindGiven},
		"automation": {orgBot, onCluster, botrun.KindAutomation},
		"wait":       {orgBot, onCluster, botrun.KindWait},
		"owner":      {regBot, onDesktop, botrun.KindOwner},
		"elsewhere":  {orgBot, botrun.Place{Instance: grn.New("acme", "instance", "two")}, botrun.KindChat},
	}}
}

// withRuns is botOwners with the runs r.
func withRuns(r *runs) identity.Option {
	return func(i *identity.Issuer) {
		botOwners()(i)
		identity.WithRuns(r)(i)
	}
}

// ofCluster is a delegation of the organization's bot for garam's own
// routes, from its instance.
func ofCluster(id string, scope ...string) identity.Delegation {
	d := delegation(acme, orgBot)
	d.Audience, d.Scope, d.BotRun = issuerName, scope, id
	return d
}

// TestIssueDelegation_IsHeldToTheRunItNames holds ADR-0475 decision 3 at
// the exchange: only a run that stands, of that bot and that place, is
// signed for.
func TestIssueDelegation_IsHeldToTheRunItNames(t *testing.T) {
	a := newAcceptor(t)
	ofDesktop := desktopDelegation(ada, regBot)
	ofDesktop.BotRun = "chat"
	personal := desktopDelegation(ada, personsBot)
	personal.BotRun = "owner"
	for name, d := range map[string]identity.Delegation{
		"a run that is over":             ofCluster("gone", "iam:document.read"),
		"a run of another place":         ofCluster("elsewhere", "iam:document.read"),
		"a run of another bot":           ofCluster("owner", "iam:document.read"),
		"a cluster's run from a desktop": ofDesktop,
		"a bot of no organization":       personal,
		// The token of the process names no run or one that stands.
		"a run that is over, for the process": ofCluster("gone", "iam:message.send"),
	} {
		r := someRuns()
		_, err := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(r)).IssueDelegation(t.Context(), d)
		assert.ErrorIs(t, err, botrun.ErrOver, name)
		assert.Empty(t, r.names, "%s: a refused exchange keeps nothing", name)
	}

	r := someRuns()
	issued, err := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(r)).
		IssueDelegation(t.Context(), ofCluster("chat", "iam:document.read"))
	require.NoError(t, err)
	assert.Equal(t, "chat", body(t, issued.Token)["bot_run"])
	assert.Equal(t, map[botrun.Place]bool{onCluster: true}, r.names, "the place is kept as one that names its runs")
}

// TestIssueDelegation_APlaceThatNamesItsRunsNamesEachOne: before its
// first run a place is given a token without one, and after it none but
// the token what runs the bot asks with while it has no run.
func TestIssueDelegation_APlaceThatNamesItsRunsNamesEachOne(t *testing.T) {
	a, r := newAcceptor(t), someRuns()
	issuer := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(r))
	issued, err := issuer.IssueDelegation(t.Context(), ofCluster("", "iam:document.read"))
	require.NoError(t, err)
	assert.NotContains(t, body(t, issued.Token), "bot_run")
	assert.Empty(t, r.names)

	r.names[onCluster], r.names[onDesktop] = true, true
	elsewhere := ofCluster("", "iam:message.send")
	elsewhere.Audience = identity.AudienceCodehub
	ofDesktop := func(audience string, scope ...string) identity.Delegation {
		d := desktopDelegation(ada, regBot)
		d.Audience, d.Scope = audience, scope
		return d
	}
	for name, d := range map[string]identity.Delegation{
		"another action":                  ofCluster("", "iam:document.read"),
		"another action beside":           ofCluster("", "iam:message.send", "iam:document.read"),
		"another audience":                elsewhere,
		"a desktop's other action":        ofDesktop(issuerName, "iam:document.read"),
		"a desktop's other action beside": ofDesktop(issuerName, "iam:message.send", "iam:document.read"),
		"a desktop's connection token":    ofDesktop(issuerName, "iam:bot.secret-use"),
		"a desktop's token elsewhere":     ofDesktop(identity.AudienceCodehub, "iam:message.send"),
	} {
		_, err := issuer.IssueDelegation(t.Context(), d)
		assert.ErrorIs(t, err, botrun.ErrNone, name)
	}
	_, err = issuer.IssueDelegation(t.Context(), ofCluster("", "iam:message.send"))
	assert.NoError(t, err, "the process polls before it has a run")
	_, err = issuer.IssueDelegation(t.Context(), ofDesktop(issuerName, "iam:message.send"))
	assert.NoError(t, err, "the hub reads the bot's mail before it has a run")
	_, err = issuer.IssueDelegation(t.Context(), desktopDelegation(ada, personsBot))
	assert.NoError(t, err, "a person's own bot has no runs")
}

// TestIssueDelegation_WorkNobodyWroteTheTurnOfGoesToGaramAlone: no other
// service is known to send the run with its question.
func TestIssueDelegation_WorkNobodyWroteTheTurnOfGoesToGaramAlone(t *testing.T) {
	a := newAcceptor(t)
	issuer := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(someRuns()))
	for id, refused := range map[string]bool{"chat": false, "given": true, "automation": true, "wait": true} {
		_, err := issuer.IssueDelegation(t.Context(), ofCluster(id, "iam:document.read"))
		require.NoError(t, err, id)
		d := ofCluster(id, "codehub:repo.read")
		d.Audience = identity.AudienceCodehub
		_, err = issuer.IssueDelegation(t.Context(), d)
		if refused {
			assert.ErrorIs(t, err, identity.ErrInvalidTarget, id)
		} else {
			assert.NoError(t, err, id)
		}
	}
}

// TestAccept_ReadsTheRunAtEveryRequest: a token opens nothing once its
// run is over, at garam's routes, in a stream held open and at a service
// that introspects it.
func TestAccept_ReadsTheRunAtEveryRequest(t *testing.T) {
	ctx := asking.With(t.Context())
	a, r := newAcceptor(t), someRuns()
	issuer := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(r))
	d := ofCluster("chat", "iam:document.read")
	d.KeyThumbprint = a.proof.Thumbprint(t)
	issued, err := issuer.IssueDelegation(ctx, d)
	require.NoError(t, err)
	atCodehub := d
	atCodehub.Audience = identity.AudienceCodehub
	shown, err := issuer.IssueDelegation(ctx, atCodehub)
	require.NoError(t, err)

	accepted, err := issuer.AcceptDelegation(ctx, presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	require.NoError(t, err)
	assert.Equal(t, botrun.Standing{ID: "chat", Kind: botrun.KindChat}, accepted.Standing)
	require.NoError(t, issuer.StillAccepted(ctx, accepted))
	claims, active, err := issuer.Introspect(ctx, identity.AudienceCodehub, shown.Token, d.KeyThumbprint)
	require.NoError(t, err)
	assert.True(t, active)
	assert.Equal(t, "chat", claims.BotRun)

	delete(r.standing, "chat")
	refused, err := issuer.AcceptDelegation(ctx, presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	assert.ErrorIs(t, err, botrun.ErrOver)
	assert.Equal(t, orgBot, refused.Bot, "the refusal is recorded under the bot")
	_, err = issuer.AcceptBotProcess(ctx, presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	assert.ErrorIs(t, err, botrun.ErrOver, "the process's routes take no run that is over")
	assert.ErrorIs(t, issuer.StillAccepted(ctx, accepted), botrun.ErrOver)
	_, active, err = issuer.Introspect(ctx, identity.AudienceCodehub, shown.Token, d.KeyThumbprint)
	require.NoError(t, err)
	assert.False(t, active)
}

// TestAccept_ATokenWithoutARunIsTakenByTheProcesssRoutesAlone: one that
// was given out before the place named a run is held to the same.
func TestAccept_ATokenWithoutARunIsTakenByTheProcesssRoutesAlone(t *testing.T) {
	a, r := newAcceptor(t), someRuns()
	issuer := a.issuer(t, liveSessions(), devices{instance: true}, withRuns(r))
	d := ofCluster("", "iam:message.send")
	d.KeyThumbprint = a.proof.Thumbprint(t)
	issued, err := issuer.IssueDelegation(t.Context(), d)
	require.NoError(t, err)
	_, err = issuer.AcceptDelegation(t.Context(), presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	require.NoError(t, err)

	r.names[onCluster] = true
	_, err = issuer.AcceptDelegation(t.Context(), presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	assert.ErrorIs(t, err, botrun.ErrNone)
	accepted, err := issuer.AcceptBotProcess(t.Context(), presenting(t, issued.Token, a.proof), botRoute, issued.Token)
	require.NoError(t, err)
	assert.Empty(t, accepted.BotRun)
}

// TestExchange_ADesktopsAssertionNamesItsRun: the claim is the
// assertion's, an empty one is refused, and no token is for a run and an
// errand both.
func TestExchange_ADesktopsAssertionNamesItsRun(t *testing.T) {
	d, r := newDesktop(t, ada), someRuns()
	r.standing["desk"] = run{regBot, botrun.Place{Session: "sid-desktop"}, botrun.KindOwner}
	issuer := assertionFixture(t, d)
	identity.WithRuns(r)(issuer)
	ask := func(jti, id string) identity.ExchangeRequest {
		return botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t), func(c map[string]any) {
			c["jti"], c["bot_run"] = jti, id
		}))
	}
	got, err := issuer.Exchange(t.Context(), ask("a", "desk"))
	require.NoError(t, err)
	assert.Equal(t, "desk", body(t, got.Token)["bot_run"])

	_, err = issuer.Exchange(t.Context(), ask("b", "chat"))
	assert.ErrorIs(t, err, botrun.ErrOver)
	_, err = issuer.Exchange(t.Context(), ask("c", ""))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
	_, err = issuer.Exchange(t.Context(), botExchange(desktopToken, d.assertion(t, regBot, dpoptest.NewKey(t))))
	assert.ErrorIs(t, err, botrun.ErrNone)
}

// TestDelegation_AnIssuerThatReadsNoRunsAnswersNoBotOfAnOrganization: it
// could not tell a place that names its runs, so it neither signs for such
// a bot nor accepts its token. A person's own bot has no runs.
func TestDelegation_AnIssuerThatReadsNoRunsAnswersNoBotOfAnOrganization(t *testing.T) {
	a := newAcceptor(t)
	unread := func(i *identity.Issuer) {
		botOwners()(i)
		identity.WithRuns(nil)(i)
	}
	issuer := a.issuer(t, liveSessions(), devices{instance: true}, unread)
	for name, d := range map[string]identity.Delegation{
		"a cluster's bot": ofCluster("", "iam:document.read"),
		"its process":     ofCluster("", "iam:message.send"),
		"a run":           ofCluster("chat", "iam:document.read"),
		"a desktop's bot": desktopDelegation(ada, regBot),
	} {
		_, err := issuer.IssueDelegation(t.Context(), d)
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
	}
	_, err := issuer.IssueDelegation(t.Context(), desktopDelegation(ada, personsBot))
	assert.NoError(t, err)

	token := a.token(t, ofCluster("", "iam:document.read"), issuerName)
	_, err = issuer.AcceptDelegation(t.Context(), presenting(t, token, a.proof), botRoute, token)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
}
