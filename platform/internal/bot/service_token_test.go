package bot_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/grn"
)

const codehubAudience = "codehub.test"

var botTokenValue = bot.BotTokenPrefix + strings.Repeat("ef", 32)

// serviceStore is botTokens holding botTokenValue as one live bot
// token, the declaration of its bot, and the installations that stand.
type serviceStore struct {
	botTokens
	bot.DeclarationStore
	botrun.Runs
	held      bot.HeldBotToken
	manifest  string
	tombstone bool
	installed bool
	switched  bool
	names     bool
	// issued is what the issuer was asked to sign.
	issued []issuedToken
}

type issuedToken struct {
	subject, actor grn.GRN
	audience       string
	lifetime       time.Duration
}

func (s *serviceStore) ResolveBotToken(_ context.Context, value string) (bot.HeldBotToken, error) {
	if value != app.HashSecret(botTokenValue) {
		return bot.HeldBotToken{}, bot.ErrBotTokenInvalid
	}
	return s.held, nil
}

func (s *serviceStore) GetDeclaration(_ context.Context, _ grn.GRN, id string) (bot.Declaration, error) {
	if s.tombstone {
		return bot.Declaration{}, bot.ErrDeclarationNotFound
	}
	object, err := bot.ParseDeclaredObject([]byte(s.manifest))
	if err != nil {
		return bot.Declaration{}, err
	}
	return bot.Declaration{ID: id, Object: object}, nil
}

func (s *serviceStore) IsInstallationLive(context.Context, grn.GRN) (bool, error) {
	return s.installed, nil
}

func (s *serviceStore) IssueDelegated(subject, actor grn.GRN, audience string, lifetime time.Duration) (string, error) {
	s.issued = append(s.issued, issuedToken{subject, actor, audience, lifetime})
	return "signed", nil
}

// naming is a Bot whose permissions.services name codehub at audience.
func naming(audience string) string {
	return `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
	"metadata":{"namespace":"team-a","name":"reviewer"},
	"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
	"permissions":{"services":[{"name":"codehub","server":"https://codehub.example","audience":"` + audience + `","scope":["codehub:repo.read"]}]}}}`
}

// Names implements botrun.Runs for the bot's place alone.
func (s *serviceStore) Names(_ context.Context, at botrun.Place) (bool, error) {
	return s.names && at == botrun.Place{Instance: s.held.Place}, nil
}

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

// newServiceExchange is a bot holding a live token with two hours left,
// whose declaration names codehub, installed in its organization.
func (s *serviceStore) SwitchedOff(_ context.Context, _, held grn.GRN) (bool, error) {
	return s.switched && held == s.held.Bot, nil
}

func newServiceExchange(t *testing.T) (bot.Service, *serviceStore) {
	t.Helper()
	deployments, err := app.ParseDeployments([]byte(
		`{"codehub":{"server":"https://codehub.example","audience":"` + codehubAudience + `"}}`))
	require.NoError(t, err)
	store := &serviceStore{
		held: bot.HeldBotToken{Bot: bot.BotGRN(self.Organization, "decl-a"), Place: self,
			KeyThumbprint: jkt, ExpiresAt: now.Add(2 * time.Hour)},
		manifest: naming(codehubAudience), installed: true,
	}
	svc := bot.NewService(store, store, nil, store, bot.Config{
		Deployments: deployments, Installations: store, ServiceTokens: store, Switches: store, Runs: store,
		Now: func() time.Time { return now },
	})
	return svc, store
}

func serviceExchange() bot.ServiceExchange {
	return bot.ServiceExchange{SubjectToken: botTokenValue, Audience: codehubAudience,
		KeyThumbprint: jkt, SpendProof: spendable}
}

// TestMintServiceToken_SignsForTheBotActingAtItsPlace is the success
// path: sub the bot, act.sub its place, the audience asked, an hour.
func TestMintServiceToken_SignsForTheBotActingAtItsPlace(t *testing.T) {
	svc, store := newServiceExchange(t)
	token, err := svc.MintServiceToken(context.Background(), serviceExchange())
	require.NoError(t, err)
	assert.Equal(t, []issuedToken{{store.held.Bot, self, codehubAudience, time.Hour}}, store.issued)
	assert.Equal(t, "signed", token.Value)
	assert.Equal(t, time.Hour, token.ExpiresIn)
	assert.Equal(t, now.Add(time.Hour), token.ExpiresAt)
}

// TestMintServiceToken_EndsNoLaterThanTheBotToken holds the lifetime
// to the subject token's, in whole seconds.
func TestMintServiceToken_EndsNoLaterThanTheBotToken(t *testing.T) {
	svc, store := newServiceExchange(t)
	store.held.ExpiresAt = now.Add(90*time.Second + 500*time.Millisecond)
	token, err := svc.MintServiceToken(context.Background(), serviceExchange())
	require.NoError(t, err)
	assert.Equal(t, 90*time.Second, token.ExpiresIn)

	store.held.ExpiresAt = now.Add(500 * time.Millisecond)
	_, err = svc.MintServiceToken(context.Background(), serviceExchange())
	assert.ErrorIs(t, err, bot.ErrBotTokenInvalid)
	assert.Len(t, store.issued, 1)
}

// TestMintServiceToken_Refuses holds each refusal to the success path
// as its control, and nothing refused is signed.
func TestMintServiceToken_Refuses(t *testing.T) {
	replayed := errors.New("spent")
	for _, tc := range []struct {
		name   string
		change func(*serviceStore, *bot.ServiceExchange)
		want   error
	}{
		{"a token not live", func(_ *serviceStore, e *bot.ServiceExchange) {
			e.SubjectToken = bot.BotTokenPrefix + strings.Repeat("00", 32)
		}, bot.ErrBotTokenInvalid},
		{"another key's proof", func(_ *serviceStore, e *bot.ServiceExchange) {
			e.KeyThumbprint = "other"
		}, bot.ErrProofKeyNotBound},
		{"a spent proof", func(_ *serviceStore, e *bot.ServiceExchange) {
			e.SpendProof = func(context.Context) error { return replayed }
		}, replayed},
		{"an audience of no deployment", func(s *serviceStore, e *bot.ServiceExchange) {
			e.Audience, s.manifest = "other.test", naming("other.test")
		}, bot.ErrServiceAudienceRefused},
		{"an app not installed", func(s *serviceStore, _ *bot.ServiceExchange) {
			s.installed = false
		}, bot.ErrServiceAudienceRefused},
		{"a declaration naming no service of the audience", func(s *serviceStore, _ *bot.ServiceExchange) {
			s.manifest = naming("other.test")
		}, bot.ErrServiceAudienceRefused},
		{"a bot no longer declared", func(s *serviceStore, _ *bot.ServiceExchange) {
			s.tombstone = true
		}, bot.ErrBotNotPlaced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store := newServiceExchange(t)
			exchange := serviceExchange()
			tc.change(store, &exchange)
			_, err := svc.MintServiceToken(context.Background(), exchange)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, store.issued)
		})
	}
}

// TestMintServiceToken_SignsNoneForABotSwitchedOff holds ADR-0368
// here: a bot token drawn before the switch buys nothing while the bot
// is off, and buys again once it is on.
func TestMintServiceToken_SignsNoneForABotSwitchedOff(t *testing.T) {
	svc, store := newServiceExchange(t)

	store.switched = true
	_, err := svc.MintServiceToken(context.Background(), serviceExchange())
	assert.ErrorIs(t, err, identity.ErrBotSwitchedOff)
	assert.Empty(t, store.issued)

	store.switched = false
	_, err = svc.MintServiceToken(context.Background(), serviceExchange())
	require.NoError(t, err)
	assert.Len(t, store.issued, 1)
}

// TestMintServiceToken_SignsNoneWhereThePlaceNamesItsRuns holds ADR-0475
// decision 3 here: a service token names no run, so a cluster that names
// the run its other tokens are for draws none this way, and one that
// never named any draws them as before.
func TestMintServiceToken_SignsNoneWhereThePlaceNamesItsRuns(t *testing.T) {
	svc, store := newServiceExchange(t)
	_, err := svc.MintServiceToken(context.Background(), serviceExchange())
	require.NoError(t, err)

	store.issued, store.names = nil, true
	exchange := serviceExchange()
	exchange.SpendProof = func(context.Context) error {
		t.Error("a refused exchange spends no proof")
		return nil
	}
	_, err = svc.MintServiceToken(context.Background(), exchange)
	assert.ErrorIs(t, err, botrun.ErrNone)
	assert.Empty(t, store.issued)
}
