package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	givenSkill   = "3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10"
	waitingSkill = "5b7e0c93-1f2a-4d6b-9e58-7a0d3c4b2e11"
	lostSkill    = "8d2f4a61-6c3b-4e97-a0d4-1b9c7e5f3a22"
)

// givenSkills offers every caller one skill it is given, one that waits
// and one whose version fails with lost.
type givenSkills struct {
	skill.Store
	asked []grn.GRN
	lost  error
}

func (g *givenSkills) Offers(_ context.Context, _, bot grn.GRN) ([]skill.Offer, error) {
	g.asked = append(g.asked, bot)
	return []skill.Offer{
		{ID: givenSkill, InUse: 2, Given: 1, Seated: true, Named: true},
		{ID: waitingSkill, InUse: 1, Seated: true},
		{ID: lostSkill, InUse: 1, Given: 1},
	}, nil
}

func (g *givenSkills) SkillVersion(_ context.Context, _ grn.GRN, id string, number int) (skill.Version, error) {
	if id == lostSkill {
		return skill.Version{}, g.lost
	}
	return skill.Version{Number: number, Name: "Refunds", Summary: "When.", Body: "Ask first.\n"}, nil
}

func lostAs(kind errorx.Kind) *givenSkills {
	return &givenSkills{lost: errorx.New(kind, "lost")}
}

// A delegated token of the one scope iam:bot.read reads what the calling
// bot is given, and no other scope does.
func TestBotSkills_ADelegatedTokenOfBotReadReadsItsOwn(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := lostAs(errorx.KindDataLoss)
	d.f.server.WithSkills(store)
	path := "/orgs/" + d.f.slug + "/bot-skills"
	read := d.issueFor(t, d.bot, org.ActionBotRead)

	listed := d.sendWith(t, http.MethodGet, path, "", read, d.proving, nil)
	require.Equal(t, http.StatusOK, listed.Code, listed.Body.String())
	assert.Equal(t, []apigen.BotSkill{{Id: givenSkill, Name: "Refunds", Summary: "When.", Places: &[]apigen.BotSkillPlace{{Kind: apigen.BotSkillPlaceBot}}}},
		decodeBody[apigen.BotSkillList](t, listed).Items, "neither one that waits nor one that does not open")

	got := d.sendWith(t, http.MethodGet, path+"/"+givenSkill, "", read, d.proving, nil)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	assert.Equal(t, 1, decodeBody[apigen.BotSkillText](t, got).Version)

	waiting := d.sendWith(t, http.MethodGet, path+"/"+waitingSkill, "", read, d.proving, nil)
	assert.Equal(t, http.StatusNotFound, waiting.Code, waiting.Body.String())
	for _, bot := range store.asked {
		assert.Equal(t, d.bot, bot, "asked of the caller")
	}

	asked := len(store.asked)
	for _, scope := range []string{org.ActionDocumentRead, org.ActionBotConfigure} {
		rec := d.sendWith(t, http.MethodGet, path, "", d.issueFor(t, d.bot, scope), d.proving, nil)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", scope, rec.Body.String())
	}
	assert.Len(t, store.asked, asked, "the store is not reached")
}

// A version that cannot be opened for now fails the list, which would
// otherwise read as the skill being gone.
func TestBotSkills_AnUnavailableKeyIsNoEmptyList(t *testing.T) {
	f, _, _, token := newBotCoworkFixture(t)
	f.server.WithSkills(lostAs(errorx.KindUnavailable))

	rec := f.bearerDo(t, http.MethodGet, f.path("/bot-skills"), "", token)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
}

func TestBotSkills_APersonIsNoBot(t *testing.T) {
	f, _, _, _ := newBotCoworkFixture(t)
	store := lostAs(errorx.KindDataLoss)
	f.server.WithSkills(store)

	rec := f.do(t, http.MethodGet, f.path("/bot-skills"), "", f.member)

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Empty(t, store.asked)
}
