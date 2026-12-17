package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// TestBotPermissionChecks_AskThePolicyWithTheBotAsPrincipal holds
// ADR-0248 at the browser route: a member who may read bots asks for a
// bot of the organization, each pair is put to the policy service with
// the bot as principal and resource and its target as the context, and
// the answer is allow or deny for each in the order asked. A person
// without `iam:bot.read`, a bot of another organization and a bot
// declared nowhere are refused.
func TestBotPermissionChecks_AskThePolicyWithTheBotAsPrincipal(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	seedAvailability(f, slug, "rev", 1)
	seedAvailability(f, "other", "theirs", 1)
	self := bot.BotGRN(slug, "rev")
	var asked []policydecision.Question
	f.answers(func(q policydecision.Question) (bool, error) {
		if q.Subject == userGRNOf("owner-sub") {
			return q.Action == org.ActionBotRead, nil
		}
		asked = append(asked, q)
		return q.Context["site"] != "paste.example" && q.Context["tool"] != "shell", nil
	})
	path := "/orgs/" + slug + "/bots/rev/permission-checks"
	body := `{"checks":[
		{"action":"site-reach","target":"example.com"},
		{"action":"site-reach","target":"paste.example"},
		{"action":"tool-call","target":"shell"},
		{"action":"secret-use","target":"deploy-key"}]}`

	rec := f.do(t, "POST", path, body, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.BotPermissionCheckAnswer](t, rec)
	var decisions []string
	for _, r := range got.Results {
		decisions = append(decisions, string(r.Action)+" "+r.Target+" "+string(r.Decision))
	}
	assert.Equal(t, []string{
		"site-reach example.com allow",
		"site-reach paste.example deny",
		"tool-call shell deny",
		"secret-use deploy-key allow",
	}, decisions)

	require.Len(t, asked, 4)
	for _, q := range asked {
		assert.Equal(t, self, q.Subject, "the bot is the principal")
		assert.Equal(t, self, q.Resource, "and the resource")
		assert.True(t, q.Probe, "a pair is a question nobody acts on")
	}
	assert.Equal(t, "iam:bot.site-reach", asked[0].Action)
	assert.Equal(t, map[string]string{"site": "example.com"}, asked[0].Context)
	assert.Equal(t, "iam:bot.tool-call", asked[2].Action)
	assert.Equal(t, map[string]string{"tool": "shell"}, asked[2].Context)
	assert.Equal(t, map[string]string{"secret": "deploy-key"}, asked[3].Context)

	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", "/orgs/"+slug+"/bots/nobody/permission-checks", body, owner).Code, "a bot declared nowhere")
	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", "/orgs/"+slug+"/bots/theirs/permission-checks", body, owner).Code,
		"a bot another organization declares, asked under this organization")
	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", path, body, other).Code,
		"a person without iam:bot.read on the organization")
}

// TestBotPermissionChecks_RefuseWhatTheRouteDoesNotAsk holds the bounds
// of a request: one to fifty pairs, each an action of the three and a
// target.
func TestBotPermissionChecks_RefuseWhatTheRouteDoesNotAsk(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	seedAvailability(f, slug, "rev", 1)
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead})
	path := "/orgs/" + slug + "/bots/rev/permission-checks"
	pair := `{"action":"tool-call","target":"git"}`

	for name, body := range map[string]string{
		"none":            `{"checks":[]}`,
		"fifty-one":       `{"checks":[` + strings.TrimSuffix(strings.Repeat(pair+",", 51), ",") + `]}`,
		"unknown action":  `{"checks":[{"action":"message-send","target":"git"}]}`,
		"no target":       `{"checks":[{"action":"tool-call","target":""}]}`,
		"target too long": `{"checks":[{"action":"tool-call","target":"` + strings.Repeat("a", 254) + `"}]}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", path, body, owner).Code, name)
	}
	fifty := `{"checks":[` + strings.TrimSuffix(strings.Repeat(pair+",", 50), ",") + `]}`
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead})
	assert.Equal(t, http.StatusOK, f.do(t, "POST", path, fifty, owner).Code, "control: fifty are asked")
	longest := `{"checks":[{"action":"tool-call","target":"` + strings.Repeat("a", 253) + `"}]}`
	assert.Equal(t, http.StatusOK, f.do(t, "POST", path, longest, owner).Code, "control: 253 bytes are asked")
}

// TestBotPermissionChecks_AskForARegisteredBotByItsSlug holds ADR-0259:
// the bot registered with an organization and active is asked about as
// the principal and the resource, by the slug of its registration; one
// still waiting and one the organization holds nothing of are not found.
func TestBotPermissionChecks_AskForARegisteredBotByItsSlug(t *testing.T) {
	f := newRegistrationFixture(t)
	waiting := f.request(t, offerBody)
	active, _ := f.activeBot(t)
	slugOf := func(b apigen.RegisteredBot) string { return b.Grn[len("grn:"+f.slug+"/iam/bot/"):] }
	var asked []policydecision.Question
	f.probe = func(q policydecision.Question) bool {
		asked = append(asked, q)
		return q.Context["site"] != "paste.example"
	}
	body := `{"checks":[{"action":"site-reach","target":"paste.example"},{"action":"site-reach","target":"example.com"}]}`

	rec := f.do(t, "POST", f.path("/bots/"+slugOf(active)+"/permission-checks"), body, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.BotPermissionCheckAnswer](t, rec)
	require.Len(t, got.Results, 2)
	assert.Equal(t, apigen.BotPermissionCheckResultDecision("deny"), got.Results[0].Decision)
	assert.Equal(t, apigen.BotPermissionCheckResultDecision("allow"), got.Results[1].Decision)
	require.Len(t, asked, 2)
	assert.Equal(t, active.Grn, asked[0].Subject.String())
	assert.Equal(t, active.Grn, asked[0].Resource.String())

	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", f.path("/bots/"+slugOf(waiting)+"/permission-checks"), body, f.admin).Code, "a registration not yet active")
	assert.Equal(t, http.StatusNotFound,
		f.do(t, "POST", f.path("/bots/personal/permission-checks"), body, f.admin).Code, "a bot the organization holds nothing of")
}
