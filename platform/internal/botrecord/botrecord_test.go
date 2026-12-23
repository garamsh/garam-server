package botrecord_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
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
	said       botrecord.Declaration
}

func (d *declaring) DeclarePersonal(
	_ context.Context, owner, bot grn.GRN, said botrecord.Declaration,
) (botrecord.PersonalBot, bool, error) {
	d.owner, d.bot, d.said = owner, bot, said
	return botrecord.PersonalBot{GRN: bot, Owner: owner, Name: said.Name}, true, nil
}

func TestDeclarePersonal_DrawsTheGRNAndRefusesABadNameOrPC(t *testing.T) {
	owner := grn.New(grn.RootOwner, "user", "ada")
	store := &declaring{}
	b, declared, err := botrecord.DeclarePersonal(context.Background(), store, owner,
		botrecord.Declaration{Name: "Reviewer", PCName: "Desk"})
	require.NoError(t, err)
	assert.True(t, declared)
	assert.True(t, botrecord.IsPersonal(store.bot), "garam draws the GRN, not the caller")
	assert.Equal(t, owner, store.owner)
	assert.Equal(t, store.bot, b.GRN)
	assert.Equal(t, botrecord.Declaration{Name: "Reviewer"}, store.said, "a PC's name goes with its ID alone")

	for _, refused := range []struct {
		said botrecord.Declaration
		want error
	}{
		{botrecord.Declaration{}, botrecord.ErrNameInvalid},
		{botrecord.Declaration{Name: "Reviewer", PC: "desk"}, botrecord.ErrPCInvalid},
		{botrecord.Declaration{Name: "Reviewer", DisplayName: "a\nb"}, botrecord.ErrDisplayNameInvalid},
		{botrecord.Declaration{Name: "Reviewer", Look: botlook.Look{Color: "Mint"}}, botlook.ErrInvalid},
	} {
		store = &declaring{}
		_, _, err = botrecord.DeclarePersonal(context.Background(), store, owner, refused.said)
		assert.ErrorIs(t, err, refused.want)
		assert.Equal(t, grn.GRN{}, store.bot, "a refused declaration reaches no store")
	}
}

func TestCheckDisplayName_RefusesWhatPeopleMayNotReadForABot(t *testing.T) {
	for _, taken := range []string{"", "검토 봇", "Sam's reviewer", "👩‍🔬", strings.Repeat("가", botrecord.MaxDisplayName)} {
		assert.NoError(t, botrecord.CheckDisplayName(taken), "%q", taken)
	}
	for _, refused := range []string{
		" ", " bot", "bot ", "bot\n", "a\tb", "a\x00b", "a\u0085b", "a\u202eb", "a\u2066b", "a\u200fb", "a\u061cb", "\xff",
		strings.Repeat("a", botrecord.MaxDisplayName+1),
	} {
		assert.ErrorIs(t, botrecord.CheckDisplayName(refused), botrecord.ErrDisplayNameInvalid, "%q", refused)
	}
}
