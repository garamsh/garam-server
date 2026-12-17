package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// registry is two organizations, acme and globex, each with its owner,
// whom every decision permits.
type registry struct {
	f       *fixture
	acme    string
	globex  string
	owner   *http.Cookie
	other   *http.Cookie
	asked   []policydecision.Question
	refused map[string]bool
}

func newRegistry(t *testing.T) *registry {
	t.Helper()
	r := &registry{f: newFixture(t), refused: map[string]bool{}}
	r.owner = r.f.sessionCookieFor(t, "owner-sub", "Owner")
	r.acme = createOrg(t, r.f, r.owner, "acme")
	r.other = r.f.sessionCookieFor(t, "other-owner-sub", "Other Owner")
	r.globex = createOrg(t, r.f, r.other, "globex")
	r.f.server.DeclareActions(requestable)
	r.f.answers(func(q policydecision.Question) (bool, error) {
		r.asked = append(r.asked, q)
		return !r.refused[q.Action], nil
	})
	return r
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func (r *registry) register(t *testing.T, slug string, actions string) {
	t.Helper()
	rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/apps",
		`{"slug":"`+slug+`","name":"Reports","instances":"one","requestedActions":`+actions+`}`, r.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func (r *registry) patch(t *testing.T, slug, body string) apigen.App {
	t.Helper()
	rec := r.f.do(t, "PATCH", "/orgs/"+r.acme+"/apps/"+slug, body, r.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.App](t, rec)
}

// approve does what `garam app approve` does to the record.
func (r *registry) approve(t *testing.T, slug string, number int) {
	t.Helper()
	_, err := r.f.apps.ChangeApp(testCtx(t), grn.New(r.acme, app.AppType, slug), false,
		func(a *app.App) error { return a.Approve(number) })
	require.NoError(t, err)
}

func (r *registry) installation(t *testing.T, orgSlug, slug string, owner *http.Cookie) apigen.Installation {
	t.Helper()
	rec := r.f.do(t, "GET", "/orgs/"+orgSlug+"/installations/"+slug, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.Installation](t, rec)
}

// permits answers the actions the standing policies of orgSlug's
// installation permit.
func (r *registry) permits(orgSlug, slug string) []string {
	var out []string
	for _, id := range r.f.policies.held() {
		text := r.f.policies.created[id].Text
		for _, action := range []string{"org.read", "project.read"} {
			if containsAll(text, `Iam::Installation::"grn:`+orgSlug+`/iam/installation/`+slug+`"`, `Iam::Action::"`+action+`"`) {
				out = append(out, "iam:"+action)
			}
		}
	}
	return out
}

// TestCreateApp_RegistersASlugOnceForEveryOwnerAndNeverAgain holds
// ADR-0192 decisions 2 and 3: a registered app is private and named
// under its organization, its slug is refused to any later
// registration, a deleted app's included, and registering is
// `iam:app.create` on the organization.
func TestCreateApp_RegistersASlugOnceForEveryOwnerAndNeverAgain(t *testing.T) {
	r := newRegistry(t)
	body := `{"slug":"reports","name":"Reports","instances":"one"}`

	r.refused[org.ActionAppCreate] = true
	rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/apps", body, r.owner)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	delete(r.refused, org.ActionAppCreate)

	rec = r.f.do(t, "POST", "/orgs/"+r.acme+"/apps", body, r.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.App](t, rec)
	assert.Equal(t, "grn:"+r.acme+"/iam/app/reports", created.Grn)
	assert.Equal(t, apigen.AppPrivate, created.Visibility)
	assert.Equal(t, orgGRNOf(r.acme), r.asked[len(r.asked)-1].Resource)

	rec = r.f.do(t, "POST", "/orgs/"+r.globex+"/apps", body, r.other)
	assert.Equal(t, http.StatusConflict, rec.Code, "another owner's")
	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme+"/apps/reports", "", r.owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = r.f.do(t, "POST", "/orgs/"+r.globex+"/apps", body, r.other)
	assert.Equal(t, http.StatusConflict, rec.Code, "a deleted app's")
}

// TestCreateApp_RefusesAnActionNoInstallationMayHold holds the
// registration's check: a floor action, a group, a wildcard and one no
// manifest declares for both principals answer 400.
func TestCreateApp_RefusesAnActionNoInstallationMayHold(t *testing.T) {
	r := newRegistry(t)
	for _, action := range []string{"iam:app.create", "iam:org.*", "iam:role-owner", "iam:group.read"} {
		rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/apps",
			`{"slug":"reports","name":"Reports","instances":"one","requestedActions":["`+action+`"]}`, r.owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, action)
	}
}

// TestPublication_InstallsElsewhereOnlyAfterApproval holds ADR-0192
// decision 3: an organization's app is not installable in another while
// private or pending, is after the approval, and a rejection is read by
// the owner alone.
func TestPublication_InstallsElsewhereOnlyAfterApproval(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	install := func() int {
		return r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other).Code
	}
	assert.Equal(t, http.StatusNotFound, install(), "private")

	pending := r.patch(t, "reports", `{"visibility":"public"}`)
	assert.Equal(t, apigen.AppPrivate, pending.Visibility)
	require.NotNil(t, pending.Review)
	assert.Equal(t, http.StatusNotFound, install(), "pending")

	_, err := r.f.apps.ChangeApp(testCtx(t), grn.New(r.acme, app.AppType, "reports"), false,
		func(a *app.App) error { return a.Reject(pending.Review.Number, "no description") })
	require.NoError(t, err)
	rejected := decodeBody[apigen.App](t, r.f.do(t, "GET", "/orgs/"+r.acme+"/apps/reports", "", r.owner))
	require.NotNil(t, rejected.RejectionReason)
	assert.Equal(t, "no description", *rejected.RejectionReason)
	assert.Nil(t, rejected.Review)

	again := r.patch(t, "reports", `{"visibility":"public"}`)
	r.approve(t, "reports", again.Review.Number)
	assert.Equal(t, http.StatusCreated, install())
	assert.Equal(t, []string{"iam:org.read"}, r.permits(r.globex, "reports"))
	for _, id := range r.f.policies.held() {
		assert.Equal(t, userGRNOf("other-owner-sub"), r.f.policies.writers[id])
		assert.NotContains(t, r.f.policies.created[id].Text, "grn:"+r.acme+"/", "only the installer's resources")
	}

	rec := r.f.do(t, "PATCH", "/orgs/"+r.acme+"/apps/reports", `{"visibility":"private"}`, r.owner)
	assert.Equal(t, http.StatusConflict, rec.Code, "another organization holds an installation")
}

// TestAppRevision_GrantsNothingUntilApprovedAndAcceptedAndDropsAtOnce
// holds ADR-0192 decision 4 on a public app's changed request.
func TestAppRevision_GrantsNothingUntilApprovedAndAcceptedAndDropsAtOnce(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	accept := func(actions string) int {
		return r.f.do(t, "POST", "/orgs/"+r.globex+"/installations/reports/accept",
			`{"actions":`+actions+`}`, r.other).Code
	}
	both := `["iam:org.read","iam:project.read"]`

	revised := r.patch(t, "reports", `{"requestedActions":`+both+`}`)
	assert.Equal(t, []string{"iam:org.read"}, revised.RequestedActions, "the approved request stands")
	assert.Equal(t, http.StatusConflict, accept(both), "not approved")

	r.approve(t, "reports", revised.Review.Number)
	assert.Equal(t, []string{"iam:org.read"}, r.permits(r.globex, "reports"), "not accepted")
	assert.Equal(t, []string{"iam:org.read"}, r.installation(t, r.globex, "reports", r.other).AcceptedActions)

	assert.Equal(t, http.StatusOK, accept(both))
	assert.ElementsMatch(t, []string{"iam:org.read", "iam:project.read"}, r.permits(r.globex, "reports"))

	dropped := r.patch(t, "reports", `{"requestedActions":["iam:project.read"]}`)
	assert.Nil(t, dropped.Review, "a drop alone waits for no review")
	assert.Equal(t, []string{"iam:project.read"}, dropped.RequestedActions)
	assert.Equal(t, []string{"iam:project.read"}, r.permits(r.globex, "reports"))
	assert.Equal(t, []string{"iam:project.read"}, r.installation(t, r.globex, "reports", r.other).AcceptedActions)
}

// TestAppRevision_DropsAtOnceWhileWhatItAddsWaits holds ADR-0192
// decision 4 on one update that both drops and adds.
func TestAppRevision_DropsAtOnceWhileWhatItAddsWaits(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	revised := r.patch(t, "reports", `{"requestedActions":["iam:project.read"]}`)

	assert.Empty(t, revised.RequestedActions)
	require.NotNil(t, revised.Review)
	assert.Empty(t, r.permits(r.globex, "reports"))
}

// lifecycle is what the server commands run on.
func (r *registry) lifecycle() app.Lifecycle {
	return app.Lifecycle{Store: r.f.apps, Policies: r.f.policies}
}

// TestLifecycle_ChangeCompletesAWithdrawalThatFailed holds what
// `garam app approve` and `reject` run: the change, then the withdrawal
// of what the approved request no longer holds.
func TestLifecycle_ChangeCompletesAWithdrawalThatFailed(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	r.f.policies.purgeFailAt = len(r.f.policies.purges) + 1
	rec = r.f.do(t, "PATCH", "/orgs/"+r.acme+"/apps/reports", `{"requestedActions":["iam:project.read"]}`, r.owner)
	require.NotEqual(t, http.StatusOK, rec.Code)
	require.Equal(t, []string{"iam:org.read"}, r.permits(r.globex, "reports"))
	held, err := r.f.apps.GetApp(testCtx(t), grn.New(r.acme, app.AppType, "reports"))
	require.NoError(t, err)
	number := held.Review.Number

	_, err = r.lifecycle().Change(testCtx(t), app.DeploymentActor, held.GRN, false,
		func(a *app.App) error { return a.Approve(number) })

	require.NoError(t, err)
	assert.Empty(t, r.permits(r.globex, "reports"))
}

// TestLifecycle_UnpublishUninstallsItFromEveryOtherOrganization holds
// what `garam app unpublish` runs.
func TestLifecycle_UnpublishUninstallsItFromEveryOtherOrganization(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	for orgSlug, owner := range map[string]*http.Cookie{r.acme: r.owner, r.globex: r.other} {
		rec := r.f.do(t, "POST", "/orgs/"+orgSlug+"/installations", `{"app":"reports"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}
	g := grn.New(r.acme, app.AppType, "reports")

	removed, err := r.lifecycle().Unpublish(testCtx(t), app.DeploymentActor, g)

	require.NoError(t, err)
	require.Len(t, removed, 1)
	assert.Empty(t, r.permits(r.globex, "reports"))
	assert.Equal(t, []string{"iam:org.read"}, r.permits(r.acme, "reports"))
	held, err := r.f.apps.GetApp(testCtx(t), g)
	require.NoError(t, err)
	assert.Equal(t, app.VisibilityPrivate, held.Visibility)
}

// TestAppChanges_AreRefusedWithoutTheirActions holds the decision each
// changing route asks.
func TestAppChanges_AreRefusedWithoutTheirActions(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/installations", `{"app":"reports"}`, r.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	for _, c := range []struct{ action, method, path, body string }{
		{org.ActionAppUpdate, "PATCH", "/apps/reports", `{"name":"Other"}`},
		{org.ActionAppDelete, "DELETE", "/apps/reports", ""},
		{org.ActionInstallationUpdate, "POST", "/installations/reports/accept", `{"actions":["iam:org.read"]}`},
	} {
		r.refused = map[string]bool{c.action: true}
		rec := r.f.do(t, c.method, "/orgs/"+r.acme+c.path, c.body, r.owner)
		assert.Equal(t, http.StatusForbidden, rec.Code, c.action)
	}
}

// TestDeleteApp_StopsItsInstallBeforeItUninstalls holds that a delete
// under way, one that failed part way included, takes no new
// installation, which asking again then deletes.
func TestDeleteApp_StopsItsInstallBeforeItUninstalls(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/installations", `{"app":"reports"}`, r.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	r.f.policies.purgeFailAt = len(r.f.policies.purges) + 1
	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme+"/apps/reports", "", r.owner)
	require.NotEqual(t, http.StatusNoContent, rec.Code)

	rec = r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)

	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme+"/apps/reports", "", r.owner)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
}

// TestCreateApp_KeepsThePlatformsSlugs holds that no organization
// takes a slug a platform app seeded later would need.
func TestCreateApp_KeepsThePlatformsSlugs(t *testing.T) {
	r := newRegistry(t)
	for slug, want := range map[string]int{
		"garam": http.StatusBadRequest, "garam-search": http.StatusBadRequest, "garamond": http.StatusCreated,
	} {
		rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/apps",
			`{"slug":"`+slug+`","name":"Reports","instances":"one"}`, r.owner)
		assert.Equal(t, want, rec.Code, slug)
	}
}

// TestDeleteApp_UninstallsItFromEveryOrganization holds ADR-0192
// decision 3's deletion.
func TestDeleteApp_UninstallsItFromEveryOrganization(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	for orgSlug, owner := range map[string]*http.Cookie{r.acme: r.owner, r.globex: r.other} {
		rec := r.f.do(t, "POST", "/orgs/"+orgSlug+"/installations", `{"app":"reports"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}

	rec := r.f.do(t, "DELETE", "/orgs/"+r.globex+"/apps/reports", "", r.other)
	assert.Equal(t, http.StatusNotFound, rec.Code, "only the owning organization deletes it")
	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme+"/apps/reports", "", r.owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.Empty(t, r.f.policies.held())
	for _, orgSlug := range []string{r.acme, r.globex} {
		_, err := r.f.apps.GetInstallation(testCtx(t), grn.New(orgSlug, app.InstallationType, "reports"))
		assert.ErrorIs(t, err, app.ErrInstallationNotFound, orgSlug)
	}
}

// TestDeleteOrg_TakesThePermitsOtherOrganizationsWroteForItsApps holds
// that deleting an organization ends, through the app lifecycle, what
// the cascade alone leaves: the installations other organizations hold
// of its apps with the permits they wrote for them.
func TestDeleteOrg_TakesThePermitsOtherOrganizationsWroteForItsApps(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotEmpty(t, r.f.policies.held(), "the install wrote its permits in globex")

	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme, "", r.other)
	assert.Equal(t, http.StatusForbidden, rec.Code, "only a member who may delete the organization ends its apps")
	assert.NotEmpty(t, r.f.policies.held())
	_, err := r.f.apps.GetInstallation(testCtx(t), grn.New(r.globex, app.InstallationType, "reports"))
	require.NoError(t, err, "a refused delete removed nothing")

	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme, "", r.owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.Empty(t, r.f.policies.held(), "globex's permits for the deleted app's installation are gone")
	_, err = r.f.apps.GetInstallation(testCtx(t), grn.New(r.globex, app.InstallationType, "reports"))
	assert.ErrorIs(t, err, app.ErrInstallationNotFound)
}

// TestDeleteOrg_UninstallsWhatItInstalledOfAnotherOrganizationsApp
// holds that the organization's own installations end with it too, with
// the permits written for them.
func TestDeleteOrg_UninstallsWhatItInstalledOfAnotherOrganizationsApp(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	rec = r.f.do(t, "DELETE", "/orgs/"+r.globex, "", r.other)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.Empty(t, r.f.policies.held())
	_, err := r.f.apps.GetApp(testCtx(t), grn.New(r.acme, app.AppType, "reports"))
	assert.NoError(t, err, "the app of another organization stands")
}

// TestDeleteOrg_StopsWhenThePermitsCannotBeTaken holds that a purge that
// fails leaves the organization standing, so asking again completes it.
func TestDeleteOrg_StopsWhenThePermitsCannotBeTaken(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	r.approve(t, "reports", r.patch(t, "reports", `{"visibility":"public"}`).Review.Number)
	rec := r.f.do(t, "POST", "/orgs/"+r.globex+"/installations", `{"app":"reports"}`, r.other)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	r.f.policies.purgeFailAt = len(r.f.policies.purges) + 1

	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme, "", r.owner)
	require.NotEqual(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, http.StatusOK, r.f.do(t, "GET", "/orgs/"+r.acme, "", r.owner).Code, "the organization still stands")

	rec = r.f.do(t, "DELETE", "/orgs/"+r.acme, "", r.owner)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Empty(t, r.f.policies.held())
}

// TestAppKeys_HoldTwoPublicHalvesUnderTheUpdateAction holds ADR-0192
// decision 5's key routes.
func TestAppKeys_HoldTwoPublicHalvesUnderTheUpdateAction(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `[]`)
	path := "/orgs/" + r.acme + "/apps/reports/keys"
	keys := make([]*rsa.PrivateKey, 3)
	for i := range keys {
		k, err := rsa.GenerateKey(rand.Reader, 3072)
		require.NoError(t, err)
		keys[i] = k
	}
	body := func(key any) string {
		jwk, ok := key.(jose.JSONWebKey)
		if !ok {
			jwk = jose.JSONWebKey{Key: key}
		}
		raw, err := json.Marshal(map[string]any{"jwk": jwk})
		require.NoError(t, err)
		return string(raw)
	}

	assert.Equal(t, http.StatusBadRequest, r.f.do(t, "POST", path, body(keys[0]), r.owner).Code, "a private key")
	r.refused[org.ActionAppUpdate] = true
	assert.Equal(t, http.StatusForbidden, r.f.do(t, "POST", path, body(&keys[0].PublicKey), r.owner).Code)
	delete(r.refused, org.ActionAppUpdate)

	named := r.f.do(t, "POST", path, body(jose.JSONWebKey{Key: &keys[0].PublicKey, KeyID: "reports-2026"}), r.owner)
	assert.Equal(t, http.StatusBadRequest, named.Code, "a kid of the owner's own")
	assert.Contains(t, named.Body.String(), "thumbprint")

	var first apigen.AppKey
	for i, want := range []int{http.StatusCreated, http.StatusCreated, http.StatusConflict} {
		rec := r.f.do(t, "POST", path, body(&keys[i].PublicKey), r.owner)
		require.Equal(t, want, rec.Code, rec.Body.String())
		if i == 0 {
			first = decodeBody[apigen.AppKey](t, rec)
		}
	}
	assert.Equal(t, http.StatusNoContent, r.f.do(t, "DELETE", path+"/"+first.Kid, "", r.owner).Code)
	assert.Len(t, decodeBody[[]apigen.AppKey](t, r.f.do(t, "GET", path, "", r.owner)), 1)
}

// TestAcceptInstallationActions_FirstCompletesAFailedWithdrawal holds
// that accepting cannot lose the permit an earlier drop failed to take.
func TestAcceptInstallationActions_FirstCompletesAFailedWithdrawal(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `["iam:org.read"]`)
	rec := r.f.do(t, "POST", "/orgs/"+r.acme+"/installations", `{"app":"reports"}`, r.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	r.f.policies.purgeFailAt = len(r.f.policies.purges) + 1
	rec = r.f.do(t, "PATCH", "/orgs/"+r.acme+"/apps/reports", `{"requestedActions":["iam:project.read"]}`, r.owner)
	require.NotEqual(t, http.StatusOK, rec.Code)
	require.Equal(t, []string{"iam:org.read"}, r.permits(r.acme, "reports"))

	rec = r.f.do(t, "POST", "/orgs/"+r.acme+"/installations/reports/accept",
		`{"actions":["iam:project.read"]}`, r.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"iam:project.read"}, r.permits(r.acme, "reports"))
}
