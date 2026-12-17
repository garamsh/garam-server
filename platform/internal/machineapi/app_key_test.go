package machineapi_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// registeredApps is the app keys' store: reports is a registered app
// and holds no key. It counts what it is read.
type registeredApps struct {
	reads    int
	keyReads []grn.GRN
}

func (a *registeredApps) RegisteredApp(_ context.Context, slug string) (bool, error) {
	a.reads++
	return slug == "reports", nil
}

func (a *registeredApps) AppKey(_ context.Context, installation grn.GRN, _ string) (operator.Key, bool, error) {
	a.keyReads = append(a.keyReads, installation)
	return operator.Key{}, false, nil
}

func (a *registeredApps) AdmitAppKey(context.Context, grn.GRN, operator.VerifiedAssertion, string, time.Duration) (time.Time, error) {
	return time.Time{}, nil
}

func (a *registeredApps) TokenInstallation(context.Context, string) (grn.GRN, error) {
	return grn.GRN{}, nil
}

// appKeyListener serves the exchange with a registered app's store
// beside the service keys of no app.
func appKeyListener(t *testing.T) (string, *http.Client, *registeredApps) {
	t.Helper()
	store := &registeredApps{}
	principals := identity.NewPrincipals(identity.PrincipalsConfig{
		Keys: identity.FixedKeys{}, Issuer: principalIssuer, Admitter: &spendingAdmitter{}, AppKeys: store,
	})
	srv := machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).WithIdentity(nil, principals)
	base, _ := serveTLS(t, srv, assertingClient)
	return base, anonymous(t), store
}

// TestExchangeClientAssertion_RoutesARegisteredAppsInstallationToItsKeys
// holds ADR-0192 decision 5's two ways from the wire: a registered
// app's installation is verified against its own keys and names no
// audience, and a platform app's is not.
func TestExchangeClientAssertion_RoutesARegisteredAppsInstallationToItsKeys(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, operator.MinKeyBits)
	require.NoError(t, err)
	base, client, store := appKeyListener(t)
	registered := grn.New("acme", "installation", "reports")
	platform := grn.New("acme", "installation", "billing")

	resp, body := exchangeForm(t, client, base, clientForm(t, private, registered, "").Encode(), nil)
	assert.Equal(t, "invalid_client", oauthError(t, body), body)
	assert.Equal(t, []grn.GRN{registered}, store.keyReads, resp.Status)

	_, body = exchangeForm(t, client, base, clientForm(t, private, registered, identity.AudiencePolicy).Encode(), nil)
	assert.Equal(t, "invalid_request", oauthError(t, body), body)
	assert.Len(t, store.keyReads, 1, "refused before a key is read")

	// This listener's issuer is off, which only the service-keys path
	// needs.
	resp, body = exchangeForm(t, client, base, clientForm(t, private, platform, identity.AudiencePolicy).Encode(), nil)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode, body)
	assert.Len(t, store.keyReads, 1)
}

// TestExchangeClientAssertion_CountsAnAddressBeforeItReadsAnything
// holds the per-address bound the specification promises.
func TestExchangeClientAssertion_CountsAnAddressBeforeItReadsAnything(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, operator.MinKeyBits)
	require.NoError(t, err)
	base, client, store := appKeyListener(t)
	form := clientForm(t, private, grn.New("acme", "installation", "reports"), "").Encode()
	for range operator.ExchangesPerSource {
		exchangeForm(t, client, base, form, nil)
	}
	require.Equal(t, operator.ExchangesPerSource, store.reads)

	resp, body := exchangeForm(t, client, base, form, nil)

	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode, body)
	assert.Equal(t, operator.ExchangesPerSource, store.reads)
}
