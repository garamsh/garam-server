package botrecord_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam/lib/grn"
)

func TestCheckName_RefusesWhatNoBotIsCalled(t *testing.T) {
	assert.NoError(t, botrecord.CheckName("Ada's reviewer"))
	assert.NoError(t, botrecord.CheckName(strings.Repeat("가", botrecord.MaxName)), "the bound counts characters")
	for name, n := range map[string]string{
		"empty": "", "blank": " \t", "past the bound": strings.Repeat("a", botrecord.MaxName+1),
		"not UTF-8": "\xff", "a NUL": "a\x00b",
	} {
		assert.ErrorIs(t, botrecord.CheckName(n), botrecord.ErrNameInvalid, name)
	}
}

func TestNewPersonalBotGRN_DrawsARootBotThatMeansNothing(t *testing.T) {
	a, err := botrecord.NewPersonalBotGRN()
	require.NoError(t, err)
	b, err := botrecord.NewPersonalBotGRN()
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
	assert.True(t, botrecord.IsPersonal(a), a.String())
	assert.Regexp(t, `^grn:root/iam/bot/pb-[0-9a-f]{32}$`, a.String())
}

func TestIsPersonal_IsABotUnderRootAlone(t *testing.T) {
	assert.True(t, botrecord.IsPersonal(grn.New(grn.RootOwner, botrecord.ServiceType, "pb-1")))
	for name, g := range map[string]grn.GRN{
		"an organization's bot": grn.New("acme", botrecord.ServiceType, "pb-1"),
		"a person":              grn.New(grn.RootOwner, "user", "pb-1"),
		"a located bot":         {Organization: grn.RootOwner, Service: "iam", ServiceType: botrecord.ServiceType, Identifier: "pb-1", Locator: "x"},
		"no identifier":         {Organization: grn.RootOwner, Service: "iam", ServiceType: botrecord.ServiceType},
	} {
		assert.False(t, botrecord.IsPersonal(g), name)
	}
}

// declaring is a Store that records what it is asked to declare.
type declaring struct {
	botrecord.Store
	owner, bot grn.GRN
	name       string
}

func (d *declaring) DeclarePersonal(_ context.Context, owner, bot grn.GRN, name string) (botrecord.PersonalBot, error) {
	d.owner, d.bot, d.name = owner, bot, name
	return botrecord.PersonalBot{GRN: bot, Owner: owner, Name: name}, nil
}

func TestDeclarePersonal_DrawsTheGRNAndRefusesABadName(t *testing.T) {
	owner := grn.New(grn.RootOwner, "user", "ada")
	store := &declaring{}
	b, err := botrecord.DeclarePersonal(context.Background(), store, owner, "Reviewer")
	require.NoError(t, err)
	assert.True(t, botrecord.IsPersonal(store.bot), "garam draws the GRN, not the caller")
	assert.Equal(t, owner, store.owner)
	assert.Equal(t, store.bot, b.GRN)

	store = &declaring{}
	_, err = botrecord.DeclarePersonal(context.Background(), store, owner, "")
	assert.ErrorIs(t, err, botrecord.ErrNameInvalid)
	assert.Equal(t, grn.GRN{}, store.bot, "a refused name reaches no store")
}
