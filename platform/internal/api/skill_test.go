package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

type madeSkills struct{ made int }

func (m *madeSkills) SkillsPage(context.Context, grn.GRN) (string, error) {
	return "", nil
}

func (m *madeSkills) CreateSkill(_ context.Context, _ grn.GRN, _, title string) (skill.Skill, error) {
	m.made++
	return skill.Skill{ID: "3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10", Name: title}, nil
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
