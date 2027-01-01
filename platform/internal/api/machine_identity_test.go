package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// ADR-0473 decision 4: a machine's identity asks the right to write
// permits of who may not already do what the identity holds, by a
// permit or a delegation.

// unreadable is a permit that names the identity and cannot be told.
var unreadable = []policyrelay.Named{{Body: policyrelay.Body{Kind: policyrelay.KindPermit}}}

func TestMachineIdentity_AnAppsKeyAsksWhatTheAppHolds(t *testing.T) {
	r := newRegistry(t)
	r.register(t, "reports", `[]`)
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	require.NoError(t, err)
	raw, err := json.Marshal(map[string]any{"jwk": jose.JSONWebKey{Key: &key.PublicKey}})
	require.NoError(t, err)
	add := func() int {
		return r.f.do(t, "POST", "/orgs/"+r.acme+"/apps/reports/keys", string(raw), r.owner).Code
	}
	r.refused[org.ActionPermitWrite] = true
	r.f.policies.naming = unreadable

	assert.Equal(t, http.StatusForbidden, add())
	delete(r.refused, org.ActionPermitWrite)
	assert.Equal(t, http.StatusCreated, add())
}

func TestMachineIdentity_ARegistrationTokenAsksWhatTheInstallationHolds(t *testing.T) {
	f := newFixture(t)
	slug, owner := requestingApp(t, f)
	held := []permission{
		{userGRNOf("owner-sub"), org.ActionInstallationCreate},
		{userGRNOf("owner-sub"), org.ActionInstanceRegister},
		{userGRNOf("owner-sub"), org.ActionInstanceReissue},
	}
	writes := permission{userGRNOf("owner-sub"), org.ActionPermitWrite}
	f.permit(held...)
	rec := f.do(t, "POST", "/orgs/"+slug+"/installations", `{"app":"deployer"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	instances := "/orgs/" + slug + "/installations/deployer/instances"

	rec = f.do(t, "POST", instances, `{}`, owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "the actions the installation accepted")

	f.decisions.ExpectedCalls = nil
	f.permit(append(held, writes)...)
	rec = f.do(t, "POST", instances, `{}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created, err := grn.Parse(decodeBody[apigen.CreatedInstance](t, rec).Instance.Grn)
	require.NoError(t, err)
	again := instances + "/" + created.Identifier + "/registration-token"

	f.decisions.ExpectedCalls = nil
	f.permit(held...)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", again, "", owner).Code)
	f.decisions.ExpectedCalls = nil
	f.permit(append(held, writes)...)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", again, "", owner).Code)
}

func TestMachineIdentity_AnOperatorsKeyAsksWhatTheOperatorHolds(t *testing.T) {
	k := newKeyFixture(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL})
	k.delegated = &operator.Grant{
		Operations: []operator.Operation{operator.OperationBotConfigure},
		ExpiresAt:  time.Now().Add(time.Hour),
	}

	assert.Equal(t, http.StatusForbidden, k.issue(t, "controller", "planned", k.admin).Code, "a delegation")
	k.delegated.ExpiresAt = time.Now().Add(-time.Hour)
	assert.Equal(t, http.StatusCreated, k.issue(t, "controller", "planned", k.admin).Code, "an expired one")
	k.delegated = nil
	k.policies.naming = unreadable
	assert.Equal(t, http.StatusForbidden, k.issue(t, "control", "planned", k.admin).Code, "a permit")
}

func TestMachineIdentity_ADelegationAsksWhatItDelegates(t *testing.T) {
	f := newFixture(t)
	cookie := f.sessionCookieFor(t, "owner-sub", "Owner")
	require.NoError(t, f.orgs.AddMember(testCtx(t),
		org.NewMembership(orgGRNOf("acme"), userGRNOf("owner-sub"), org.RoleOwner)))
	controller := operatorGRNOf("acme", "controller")
	write := func() int {
		return f.doVersioned(t, "PUT", "/orgs/acme/operators/hosted/delegation", operator.ContractVersion,
			grantBody(controller, time.Now().Add(time.Hour)), cookie).Code
	}
	f.permit()

	assert.Equal(t, http.StatusForbidden, write())
	f.authority.EXPECT().WriteGrant(mock.Anything, mock.Anything).
		Return(&operator.Grant{ID: "grant-1", Org: orgGRNOf("acme")}, true, nil).Once()
	f.decisions.ExpectedCalls = nil
	f.permit(permission{userGRNOf("owner-sub"), org.ActionPermitWrite})
	assert.Equal(t, http.StatusCreated, write())
}

// An app's key asks what names the app itself, beside its installation
// here, and a registration token what names the instance.
func TestMachineIdentity_AsksWhatNamesEachIdentity(t *testing.T) {
	t.Run("the app", func(t *testing.T) {
		f := newFixture(t)
		slug, owner := requestingApp(t, f)
		held := []permission{
			{userGRNOf("owner-sub"), org.ActionInstallationCreate},
			{userGRNOf("owner-sub"), org.ActionAppUpdate},
			{userGRNOf("owner-sub"), org.ActionOrgRead},
			{userGRNOf("owner-sub"), org.ActionProjectRead},
		}
		f.permit(held...)
		rec := f.do(t, "POST", "/orgs/"+slug+"/installations", `{"app":"deployer"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		key, err := rsa.GenerateKey(rand.Reader, 3072)
		require.NoError(t, err)
		raw, err := json.Marshal(map[string]any{"jwk": jose.JSONWebKey{Key: &key.PublicKey}})
		require.NoError(t, err)
		add := func() int {
			return f.do(t, "POST", "/orgs/"+slug+"/apps/deployer/keys", string(raw), owner).Code
		}
		f.policies.namingOf = map[grn.GRN][]policyrelay.Named{grn.New(slug, app.AppType, "deployer"): unreadable}
		assert.Equal(t, http.StatusForbidden, add())
		f.policies.namingOf = nil
		assert.Equal(t, http.StatusCreated, add())
	})
	t.Run("the instance", func(t *testing.T) {
		f := newFixture(t)
		slug, owner := requestingApp(t, f)
		f.permit(
			permission{userGRNOf("owner-sub"), org.ActionInstallationCreate},
			permission{userGRNOf("owner-sub"), org.ActionInstanceRegister},
			permission{userGRNOf("owner-sub"), org.ActionInstanceReissue},
			permission{userGRNOf("owner-sub"), org.ActionOrgRead},
			permission{userGRNOf("owner-sub"), org.ActionProjectRead},
		)
		rec := f.do(t, "POST", "/orgs/"+slug+"/installations", `{"app":"deployer"}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		instances := "/orgs/" + slug + "/installations/deployer/instances"
		rec = f.do(t, "POST", instances, `{}`, owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		created, err := grn.Parse(decodeBody[apigen.CreatedInstance](t, rec).Instance.Grn)
		require.NoError(t, err)
		again := instances + "/" + created.Identifier + "/registration-token"

		f.policies.namingOf = map[grn.GRN][]policyrelay.Named{created: unreadable}
		assert.Equal(t, http.StatusForbidden, f.do(t, "POST", again, "", owner).Code)
		f.policies.namingOf = nil
		assert.Equal(t, http.StatusCreated, f.do(t, "POST", again, "", owner).Code)
	})
}
