package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/skill"
)

const engineSkill = "3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10"

// targetedSkills holds one skill naming held, and counts the writes that
// reached it.
type targetedSkills struct {
	skill.Store
	held   []string
	writes int
}

func (s *targetedSkills) SkillsPage(context.Context, grn.GRN) (string, error) { return "", nil }

func (s *targetedSkills) ReadSkills(context.Context, grn.GRN, ...string) ([]skill.Entry, error) {
	return []skill.Entry{{
		ID: engineSkill, Page: &skill.Page{Text: skill.Text{Name: "Refunds"}, Version: 1},
		Target: skill.Target{Teams: []string{}, Bots: s.held},
	}}, nil
}

func (s *targetedSkills) ApplySkill(context.Context, grn.GRN, skill.Application) error {
	s.writes++
	return nil
}

func (s *targetedSkills) ChangeSkill(context.Context, grn.GRN, skill.Change) error {
	s.writes++
	return nil
}

// enginedOrg is an organization whose cluster runs claude-code, which
// takes skills, and adam, which takes none, with a declared bot of each
// and of an engine the cluster does not run.
type enginedOrg struct {
	f                   *fixture
	owner               *http.Cookie
	slug, path          string
	instance            grn.GRN
	store               *targetedSkills
	claude, adam, codex string
}

func newEnginedOrg(t *testing.T) *enginedOrg {
	t.Helper()
	f := newFixture(t)
	owner, slug, instanceGRN, path := declaringOrg(t, f)
	instance, err := grn.Parse(instanceGRN)
	require.NoError(t, err)
	o := &enginedOrg{f: f, owner: owner, slug: slug, path: path, instance: instance, store: &targetedSkills{}}
	o.reportsEngines([]connection.Engine{{Name: "claude-code", Skills: true}, {Name: "adam"}})
	for id, harness := range map[string]string{"on-claude": "claude-code", "on-adam": "adam", "on-codex": "codex"} {
		object, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",` +
			`"metadata":{"namespace":"team-a","name":"` + id + `"},` +
			`"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"` + harness + `"}}}`))
		require.NoError(t, err)
		_, _, err = f.declared.Declare(testCtx(t), instance, id, object)
		require.NoError(t, err)
	}
	o.claude = bot.BotGRN(slug, "on-claude").String()
	o.adam = bot.BotGRN(slug, "on-adam").String()
	o.codex = bot.BotGRN(slug, "on-codex").String()
	// The owner may do everything here: what is refused below is refused
	// for the bot's engine.
	f.decisions.ExpectedCalls = nil
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	f.server.WithCowork(struct{ document.NodeStore }{}).WithSkills(o.store).WithPublicSkills(neverRead())
	return o
}

// reportsEngines replaces the engines of the cluster's report.
func (o *enginedOrg) reportsEngines(engines []connection.Engine) {
	kept := o.f.reports.kept[o.instance.String()]
	report := *kept.Report
	report.Engines = engines
	kept.Report = &report
	o.f.reports.kept[o.instance.String()] = kept
}

// giving is each call that names target for a skill, by what it does.
func (o *enginedOrg) giving(target string) []struct{ name, method, path, body string } {
	skills := "/orgs/" + o.slug + "/skills"
	return []struct{ name, method, path, body string }{
		{"apply", http.MethodPost, skills + "/" + engineSkill + "/versions",
			`{"pageVersion":1,"seen":0,"target":` + target + `}`},
		{"change", http.MethodPatch, skills + "/" + engineSkill, `{"seen":1,"target":` + target + `}`},
		{"add public", http.MethodPost, "/orgs/" + o.slug + "/skills/public",
			`{"skill":"refunds","version":1,"sha256":"x","language":"en","target":` + target + `}`},
	}
}

// refusedForEngine reports whether rec refused for the bot's engine.
func refusedForEngine(t *testing.T, code int, body []byte) bool {
	t.Helper()
	if code != http.StatusConflict {
		return false
	}
	assert.Contains(t, string(body), `"skill.engine_takes_none"`)
	return true
}

// A skill is newly given to no bot whose engine takes none, and nothing
// is written; a bot that takes skills, every bot, and a bot the skill
// names already are not refused (garam ADR-0526).
func TestOrgSkills_ABotWhoseEngineTakesNoneIsNotNewlyNamed(t *testing.T) {
	o := newEnginedOrg(t)

	for name, bot := range map[string]string{"takes none": o.adam, "not on the cluster": o.codex} {
		for _, call := range o.giving(`{"bots":["` + o.claude + `","` + bot + `"]}`) {
			rec := o.f.do(t, call.method, call.path, call.body, o.owner)

			assert.True(t, refusedForEngine(t, rec.Code, rec.Body.Bytes()),
				"%s, %s: %d %s", name, call.name, rec.Code, rec.Body.String())
		}
	}
	assert.Zero(t, o.store.writes, "nothing is written")

	for name, target := range map[string]string{
		"a bot that takes skills": `{"bots":["` + o.claude + `"]}`,
		"every bot":               `{"all":true}`,
		"no bot":                  `{"bots":[]}`,
	} {
		for _, call := range o.giving(target) {
			rec := o.f.do(t, call.method, call.path, call.body, o.owner)

			assert.False(t, refusedForEngine(t, rec.Code, rec.Body.Bytes()), "%s, %s", name, call.name)
		}
	}
	assert.Equal(t, 6, o.store.writes, "apply and change reach the store")

	o.store.held = []string{o.adam}
	for _, call := range o.giving(`{"bots":["` + o.adam + `"]}`)[:2] {
		rec := o.f.do(t, call.method, call.path, call.body, o.owner)

		assert.Less(t, rec.Code, http.StatusMultipleChoices, "%s, held already: %s", call.name, rec.Body.String())
	}
}

// A bot the caller may not read is refused as any bot that is not
// theirs to name, and the answer says nothing of its engine.
func TestOrgSkills_ABotNotReadIsNotSaidToTakeNone(t *testing.T) {
	o := newEnginedOrg(t)
	o.f.decisions.ExpectedCalls = nil
	o.f.answers(func(q policydecision.Question) (bool, error) {
		return q.Resource.String() != o.adam, nil
	})

	for _, call := range o.giving(`{"bots":["` + o.adam + `"]}`) {
		rec := o.f.do(t, call.method, call.path, call.body, o.owner)

		assert.NotContains(t, rec.Body.String(), "engine", call.name)
	}
}

// Where no report says which engines run, as from a connector of an
// earlier release, no bot is refused a skill.
func TestOrgSkills_AClusterThatSaysNoEnginesRefusesNoBot(t *testing.T) {
	o := newEnginedOrg(t)
	o.reportsEngines(nil)

	for _, call := range o.giving(`{"bots":["` + o.adam + `","` + o.codex + `"]}`) {
		rec := o.f.do(t, call.method, call.path, call.body, o.owner)

		assert.False(t, refusedForEngine(t, rec.Code, rec.Body.Bytes()), "%s: %s", call.name, rec.Body.String())
	}
	assert.Equal(t, 2, o.store.writes)
}

// Every answer of a declared Bot says whether it takes skills.
func TestDeclaration_SaysWhetherItsBotTakesSkills(t *testing.T) {
	o := newEnginedOrg(t)
	none := bot.ReasonEngineTakesNone

	rec := o.f.do(t, http.MethodGet, o.path+"/on-adam", "", o.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, &apigen.SkillSupport{State: apigen.SkillSupportUnavailable, Reason: &none},
		decodeBody[apigen.Declaration](t, rec).SkillSupport)

	rec = o.f.do(t, http.MethodGet, o.path, "", o.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	states := map[string]apigen.SkillSupportState{}
	for _, d := range decodeBody[apigen.DeclarationList](t, rec).Declarations {
		require.NotNil(t, d.SkillSupport, d.Id)
		states[d.Id] = d.SkillSupport.State
	}
	assert.Equal(t, map[string]apigen.SkillSupportState{
		"on-claude": apigen.SkillSupportAvailable,
		"on-adam":   apigen.SkillSupportUnavailable,
		"on-codex":  apigen.SkillSupportUnavailable,
	}, states)

	rec = o.f.do(t, http.MethodPut, o.path+"/on-claude", `{"object":`+declaredBot("on-claude")+`}`, o.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, &apigen.SkillSupport{State: apigen.SkillSupportAvailable},
		decodeBody[apigen.Declaration](t, rec).SkillSupport)
}

// A model route says what of it each engine of the cluster runs.
func TestListModelRoutes_SaysWhatEachEngineRuns(t *testing.T) {
	o := newEnginedOrg(t)

	rec := o.f.do(t, http.MethodGet, "/orgs/"+o.slug+"/model-routes", "", o.owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	routes := decodeBody[apigen.ModelRouteList](t, rec).Routes
	require.Len(t, routes, 1)
	require.NotNil(t, routes[0].Engines)
	models := []string{"claude-sonnet-4-5"}
	assert.Equal(t, []apigen.ModelRouteEngine{
		{Name: "claude-code", Models: models}, {Name: "adam", Models: models},
	}, *routes[0].Engines)
}
