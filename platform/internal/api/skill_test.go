package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

type madeSkills struct {
	skill.Store
	made int
}

func (m *madeSkills) SkillsPage(context.Context, grn.GRN) (string, error) {
	return "", nil
}

func (m *madeSkills) CreateSkill(_ context.Context, _ grn.GRN, _, title string) (skill.Skill, error) {
	m.made++
	return skill.Skill{ID: "3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10", Name: title}, nil
}

func (m *madeSkills) SkillRefs(context.Context, grn.GRN) ([]skill.Ref, error) {
	return nil, nil
}

func (m *madeSkills) ReadSkills(context.Context, grn.GRN, ...string) ([]skill.Entry, error) {
	return nil, nil
}

// A member who holds iam:bot.configure on one bot alone applies no
// skill and is told so: skills ask it on the organization.
func TestOrgSkills_AGrantOnOneBotIsNoRightToApply(t *testing.T) {
	f, _, bot, _ := newBotCoworkFixture(t)
	f.server.WithSkills(&madeSkills{})
	one := mustGRN(t, bot.Grn)
	f.grants = func(q policydecision.Question) bool {
		return q.Action == org.ActionBotConfigure && q.Resource == one
	}
	skillPath := f.path("/skills/3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10")

	applied := f.do(t, http.MethodPost, skillPath+"/versions", `{"pageVersion":1,"seen":0,"target":{"all":true}}`, f.member)
	listed := f.do(t, http.MethodGet, f.path("/skills"), "", f.member)

	assert.Equal(t, http.StatusForbidden, applied.Code, applied.Body.String())
	require.Equal(t, http.StatusOK, listed.Code, listed.Body.String())
	assert.False(t, decodeBody[apigen.OrgSkillList](t, listed).MayApply)
}

// A bot makes no skill, whatever its token's scope and the policy
// service allow it.
func TestCreateOrgSkill_ABotIsRefused(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	allowEverything := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = allowEverything, allowEverything
	store := &madeSkills{}
	d.f.server.WithCowork(struct{ document.NodeStore }{}).WithSkills(store)

	rec := d.sendWith(t, http.MethodPost, "/orgs/"+d.f.slug+"/skills", `{"title":"Mine"}`,
		d.issueFor(t, d.bot, org.ActionDocumentWrite), d.proving, nil)

	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "only a person")
	assert.Zero(t, store.made)
}

// A registered bot manages no skill and reads none here, holding the
// actions a person would need for it: the store is not reached.
func TestOrgSkills_ARegisteredBotIsRefused(t *testing.T) {
	f, _, bot, token := newBotCoworkFixture(t)
	f.server.WithSkills(&madeSkills{})
	for _, action := range []string{org.ActionBotConfigure, org.ActionDocumentRead} {
		f.allowed[permission{mustGRN(t, bot.Grn), action}] = true
		f.allowed[permission{userGRNOf("member-sub"), action}] = true
	}
	one := "/skills/3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10"
	for _, call := range []struct{ method, path, body string }{
		{http.MethodGet, "/skills", ""},
		{http.MethodGet, one, ""},
		{http.MethodPost, one + "/versions", `{"pageVersion":1,"seen":0,"target":{"all":true}}`},
		{http.MethodGet, one + "/versions/1", ""},
		{http.MethodPatch, one, `{"on":false}`},
		{http.MethodDelete, one, ""},
	} {
		rec := f.bearerDo(t, call.method, f.path(call.path), call.body, token)

		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s: %s", call.method, call.path, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "only a person", "%s %s", call.method, call.path)
	}
}
