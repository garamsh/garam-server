package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/skill"
)

var publicSkillCalls = []struct{ method, path, body string }{
	{http.MethodGet, "/public-skills", ""},
	{http.MethodPost, "/skills/public", `{"skill":"refunds","version":1,"sha256":"x","language":"en","target":{"all":true}}`},
	{http.MethodGet, "/skills/3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10/current", ""},
}

// neverRead is a list of public skills nothing was read into.
func neverRead() *skill.Catalog {
	return skill.NewCatalog("https://dl.garam.test/catalog.json", time.Now)
}

// A registered bot is given no public skill and no current one, holding
// the actions a person would need for them. The store holds no method
// these calls use, so one that reached it would panic.
func TestPublicSkills_ARegisteredBotIsRefused(t *testing.T) {
	f, _, bot, token := newBotCoworkFixture(t)
	f.server.WithSkills(&madeSkills{}).WithPublicSkills(neverRead())
	for _, action := range []string{org.ActionBotConfigure, org.ActionDocumentRead, org.ActionDocumentWrite} {
		f.allowed[permission{mustGRN(t, bot.Grn), action}] = true
	}
	for _, call := range publicSkillCalls {
		path := call.path
		if path != "/public-skills" {
			path = f.path(path)
		}

		rec := f.bearerDo(t, call.method, path, call.body, token)

		// The list takes a session alone, so a credential is none to it.
		want := http.StatusForbidden
		if path == "/public-skills" {
			want = http.StatusUnauthorized
		}
		assert.Equal(t, want, rec.Code, "%s %s: %s", call.method, path, rec.Body.String())
		if want == http.StatusForbidden {
			assert.Contains(t, rec.Body.String(), "only a person", "%s %s", call.method, path)
		}
	}
}

// Nor is a token delegated to a bot, whatever its scope.
func TestPublicSkills_ADelegatedTokenIsRefused(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	allowEverything := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = allowEverything, allowEverything
	d.f.server.WithCowork(struct{ document.NodeStore }{}).WithSkills(&madeSkills{}).WithPublicSkills(neverRead())
	token := d.issueFor(t, d.bot, org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionBotConfigure)

	for _, call := range publicSkillCalls {
		path := call.path
		if path != "/public-skills" {
			path = "/orgs/" + d.f.slug + path
		}

		rec := d.sendWith(t, call.method, path, call.body, token, d.proving, nil)

		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code,
			"%s %s: %s", call.method, path, rec.Body.String())
	}
}

// A person is told the list is not there: none named, or never read.
func TestPublicSkills_AListNeverReadIsUnavailable(t *testing.T) {
	f, _, _, _ := newBotCoworkFixture(t)
	f.server.WithSkills(&madeSkills{})

	unnamed := f.do(t, http.MethodGet, "/public-skills", "", f.member)
	assert.Equal(t, http.StatusServiceUnavailable, unnamed.Code, unnamed.Body.String())

	f.server.WithPublicSkills(neverRead())
	unread := f.do(t, http.MethodGet, "/public-skills", "", f.member)
	assert.Equal(t, http.StatusServiceUnavailable, unread.Code, unread.Body.String())
}
