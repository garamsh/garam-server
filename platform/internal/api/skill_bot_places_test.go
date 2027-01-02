package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// placedSkills offers a skill named to the bot and through two teams,
// and one given to every bot.
type placedSkills struct {
	givenSkills
	eng, ops string
}

func (p *placedSkills) Offers(context.Context, grn.GRN, grn.GRN) ([]skill.Offer, error) {
	return []skill.Offer{
		{ID: givenSkill, InUse: 1, Given: 1, Named: true, Through: []string{p.eng, p.ops}},
		{ID: waitingSkill, InUse: 1, Given: 1, ToAll: true},
	}, nil
}

// Every place is said, and a team is named only to a token that carries
// iam:group.read and to a bot that may read it (garam ADR-0523 decision
// 5).
func TestBotSkills_SaysEveryPlaceAndNamesOnlyTeamsTheBotReads(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	eng := grn.New(d.f.slug, org.ServiceTypeGroup, "eng")
	ops := grn.New(d.f.slug, org.ServiceTypeGroup, "ops")
	for g, name := range map[grn.GRN]string{eng: "Engineering", ops: "Operations"} {
		require.NoError(t, d.f.orgs.CreateGroup(t.Context(), org.NewGroup(g, name, orgGRNOf(d.f.slug))))
	}
	d.f.probe = func(q policydecision.Question) bool { return q.Resource != ops }
	d.f.server.WithSkills(&placedSkills{givenSkills: *lostAs(0), eng: eng.String(), ops: ops.String()})
	engineering := "Engineering"
	named := apigen.BotSkillPlace{Kind: apigen.BotSkillPlaceBot}
	unnamed := apigen.BotSkillPlace{Kind: apigen.BotSkillPlaceTeam}
	everyBot := []apigen.BotSkillPlace{{Kind: apigen.BotSkillPlaceOrganization}}

	for scope, want := range map[string][]apigen.BotSkillPlace{
		org.ActionBotRead: {named, unnamed, unnamed},
		org.ActionBotRead + " " + org.ActionGroupRead: {named, {Kind: apigen.BotSkillPlaceTeam, Name: &engineering}, unnamed},
	} {
		token := d.issueFor(t, d.bot, strings.Fields(scope)...)

		rec := d.sendWith(t, http.MethodGet, "/orgs/"+d.f.slug+"/bot-skills", "", token, d.proving, nil)

		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", scope, rec.Body.String())
		items := decodeBody[apigen.BotSkillList](t, rec).Items
		require.Len(t, items, 2, scope)
		assert.Equal(t, want, *items[0].Places, scope)
		assert.Equal(t, everyBot, *items[1].Places, scope)
	}
}
