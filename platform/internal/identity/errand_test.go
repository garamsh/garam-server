package identity_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/grn"
)

const errandID = "7f9c24e8-3b12-4f0a-9d6e-5a1b2c3d4e5f"

// oneRun is an errand whose third run is at work for the word it holds.
type oneRun document.ErrandWord

func (o oneRun) RunOf(_ context.Context, w document.ErrandWord) (int, error) {
	if w != document.ErrandWord(o) {
		return 0, document.ErrErrandState
	}
	return 3, nil
}

type scoutRecord struct{ scout, owner grn.GRN }

func (s scoutRecord) GetPersonal(_ context.Context, g grn.GRN) (botrecord.PersonalBot, error) {
	if g != s.scout {
		return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
	}
	return botrecord.PersonalBot{GRN: g, Owner: s.owner}, nil
}

func (scoutRecord) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, nil }

// TestExchange_AnErrandsTokenIsForItsRunAlone holds ADR-0395 decision
// 12 at the exchange: a personal bot has a token only for the run its
// key took, for garam itself, and for reading and writing pages.
func TestExchange_AnErrandsTokenIsForItsRunAlone(t *testing.T) {
	scout := grn.New(grn.RootOwner, "bot", "pb-scout")
	d := newDesktop(t, ada)
	bound := dpoptest.NewKey(t)
	word := document.ErrandWord{Owner: ada.String(), Bot: scout.String(), ID: errandID, Session: "sid-desktop", Key: bound.Thumbprint(t)}
	issuer := errandIssuer(t, d, scout, oneRun(word))
	ask := func(bot grn.GRN, key *dpoptest.Key, edit func(*identity.ExchangeRequest)) (identity.Exchanged, error) {
		req := botExchange(desktopToken, d.assertion(t, bot, key))
		req.Audience, req.Scope, req.Errand = issuer.Identifier(), "iam:document.read iam:document.write", errandID
		if edit != nil {
			edit(&req)
		}
		return issuer.Exchange(t.Context(), req)
	}

	got, err := ask(scout, bound, nil)
	require.NoError(t, err)
	claims := body(t, got.Token)
	assert.Equal(t, errandID, claims["errand"])
	assert.Equal(t, float64(3), claims["run"])
	assert.Equal(t, ada.String(), claims["sub"])
	assert.Equal(t, scout.String(), claims["act"].(map[string]any)["sub"])

	for name, c := range map[string]struct {
		bot  grn.GRN
		key  *dpoptest.Key
		edit func(*identity.ExchangeRequest)
		want error
	}{
		"a key that did not take the run": {scout, dpoptest.NewKey(t), nil, identity.ErrInvalidGrant},
		"another errand":                  {scout, bound, func(r *identity.ExchangeRequest) { r.Errand = "another" }, identity.ErrInvalidGrant},
		"no errand":                       {scout, bound, func(r *identity.ExchangeRequest) { r.Errand = "" }, identity.ErrInvalidGrant},
		"an organization's bot":           {regBot, bound, nil, identity.ErrInvalidGrant},
		"another audience":                {scout, bound, func(r *identity.ExchangeRequest) { r.Audience = "policy" }, identity.ErrInvalidTarget},
		"a wider scope":                   {scout, bound, func(r *identity.ExchangeRequest) { r.Scope += " iam:document.manage" }, identity.ErrInvalidRequest},
		"no actor":                        {scout, bound, func(r *identity.ExchangeRequest) { r.ActorToken, r.ActorTokenType, r.Scope = "", "", "" }, identity.ErrInvalidRequest},
	} {
		_, err := ask(c.bot, c.key, c.edit)
		assert.ErrorIs(t, err, c.want, name)
	}
}

// TestAcceptDelegation_RefusesAnErrandsToken holds the one thing that
// keeps a run's token from the machine API.
func TestAcceptDelegation_RefusesAnErrandsToken(t *testing.T) {
	scout := grn.New(grn.RootOwner, "bot", "pb-scout")
	d := newDesktop(t, ada)
	bound := dpoptest.NewKey(t)
	issuer := errandIssuer(t, d, scout, oneRun{Owner: ada.String(), Bot: scout.String(), ID: errandID, Session: "sid-desktop", Key: bound.Thumbprint(t)})
	req := botExchange(desktopToken, d.assertion(t, scout, bound))
	req.Audience, req.Scope, req.Errand = issuer.Identifier(), "iam:document.read", errandID
	issued, err := issuer.Exchange(t.Context(), req)
	require.NoError(t, err)

	asked := presenting(t, issued.Token, bound)
	_, err = issuer.AcceptDelegation(t.Context(), asked, botRoute, issued.Token)
	require.ErrorIs(t, err, identity.ErrInsufficientScope)
	got, err := issuer.AcceptErrandOrDelegation(t.Context(), asked, botRoute, issued.Token)
	require.NoError(t, err, "control: the same request, whose proof the refusal did not spend")
	assert.Equal(t, errandID, got.Errand)
	assert.Equal(t, 3, got.Run)
}

func errandIssuer(t *testing.T, d desktop, scout grn.GRN, errands identity.Errands) *identity.Issuer {
	t.Helper()
	return desktopIssuer(t, d, func(i *identity.Issuer) {
		identity.WithBotOwners(nil, nil, scoutRecord{scout, ada})(i)
		identity.WithErrands(errands)(i)
	})
}
