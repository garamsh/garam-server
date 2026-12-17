package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

const personalTokenURL = "https://machine.garam.test/oauth/token"

// personalInstance installs the connector for user and makes one
// instance of it, as the /me/installations routes do.
func personalInstance(t *testing.T, s *apppg.Store, user grn.GRN) (*app.Installation, *app.Instance) {
	t.Helper()
	ctx := context.Background()
	connector, err := s.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, "garam-bot-connector"))
	require.NoError(t, err)
	installation, err := app.NewPersonalInstallation(user, connector)
	require.NoError(t, err)
	created, err := s.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	i, err := app.NewInstance(created, user, app.DetailsPatch{})
	require.NoError(t, err)
	instance, err := s.CreateInstance(ctx, i)
	require.NoError(t, err)
	return created, instance
}

// registerPersonal registers instance under a fresh key through the
// service and exchanges one assertion for a token, answering the key
// and the token.
func registerPersonal(t *testing.T, svc app.Service, s *apppg.Store, instance grn.GRN) (*rsa.PrivateKey, *app.Token) {
	t.Helper()
	ctx := context.Background()
	registration, _, err := app.IssueRegistrationToken(ctx, s, instance)
	require.NoError(t, err)
	private, err := rsa.GenerateKey(rand.Reader, app.MinKeyBits)
	require.NoError(t, err)
	jwk, err := json.Marshal(jose.JSONWebKey{Key: &private.PublicKey, Algorithm: "RS256", Use: "sig"})
	require.NoError(t, err)
	bound, err := svc.Register(ctx, "192.0.2.1", registration, jwk)
	require.NoError(t, err)
	require.Equal(t, instance, bound)
	token, err := svc.ExchangeAssertion(ctx, "192.0.2.1", instance,
		assertion(t, private, instance, personalTokenURL, freshJTI(t), time.Now()))
	require.NoError(t, err)
	return private, token
}

// TestPersonalCluster_APersonInstallsTheConnectorAndHoldsManyInstances
// holds ADR-0254 decisions 1 and 3: a person's installation of
// garam-bot-connector and its instances are written under the person's
// segment, with the person as the one owner, an instance more than the
// default cluster's one. Registration, key exchange and removal are
// held by the two tests below.
func TestPersonalCluster_APersonInstallsTheConnectorAndHoldsManyInstances(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	user := seedPerson(t, p)
	s := apppg.New(p)

	connector, err := s.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, "garam-bot-connector"))
	require.NoError(t, err)
	installation, err := app.NewPersonalInstallation(user, connector)
	require.NoError(t, err)
	created, err := s.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	assert.Equal(t, user, created.User)
	assert.Equal(t, grn.GRN{}, created.Organization)
	assert.Equal(t, "grn:user-pat/iam/installation/garam-bot-connector", created.GRN.String())

	_, err = s.CreateInstallation(ctx, installation)
	assert.ErrorIs(t, err, app.ErrInstallationExists, "one installation of an app per person")

	var first, second *app.Instance
	for _, into := range []**app.Instance{&first, &second} {
		i, err := app.NewInstance(created, user, app.DetailsPatch{})
		require.NoError(t, err)
		*into, err = s.CreateInstance(ctx, i)
		require.NoError(t, err)
		assert.Equal(t, user, (*into).User)
		assert.Equal(t, user, (*into).Owner())
	}
	assert.NotEqual(t, first.GRN, second.GRN)
	assert.True(t, app.IsInstanceGRN(first.GRN))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM instances WHERE installation_grn = $1`, created.GRN.String()))

	listed, err := s.ListUserInstallations(ctx, user)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, created.GRN, listed[0].GRN)

	// The default cluster keeps its one instance, beside the registered one.
	_, err = s.EnsurePersonalDefaultInstance(ctx, user)
	require.NoError(t, err)
	listed, err = s.ListUserInstallations(ctx, user)
	require.NoError(t, err)
	assert.Len(t, listed, 2)
	_, err = p.Exec(ctx, `INSERT INTO instances
		SELECT (jsonb_populate_record(NULL::instances, to_jsonb(i) || jsonb_build_object('grn', 'grn:user-pat/iam/instance/dup'))).*
		FROM instances i WHERE i.installation_grn = 'grn:user-pat/iam/installation/garam-default-cluster'`)
	require.Error(t, err, "a second instance of the default cluster's installation is still refused")

	removed, err := s.DeleteInstallation(ctx, created.GRN)
	require.NoError(t, err)
	assert.ElementsMatch(t, []grn.GRN{first.GRN, second.GRN}, removed)
}

// TestPersonalCluster_ARegistrationAndAnExchangeServeAPersonsInstance
// holds ADR-0254 decision 3: the registration and key exchange of an
// instance under grn:user-<id>/iam/instance/<id> run as an
// organization's do, and the token they mint resolves to that
// instance and reads no organization.
func TestPersonalCluster_ARegistrationAndAnExchangeServeAPersonsInstance(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	user := seedPerson(t, p)
	s := apppg.New(p)
	_, instance := personalInstance(t, s, user)
	svc := app.NewService(s, app.Config{TokenEndpoint: operator.NewTokenEndpoint(personalTokenURL, "")})

	_, token := registerPersonal(t, svc, s, instance.GRN)
	assert.Equal(t, instance.GRN, token.Instance)
	assert.Equal(t, "grn:user-pat/iam/instance/"+instance.GRN.Identifier, instance.GRN.String())
	resolved, err := s.ResolveToken(ctx, app.HashSecret(token.Value))
	require.NoError(t, err)
	assert.Equal(t, instance.GRN, resolved.Instance)
}

// TestPersonalCluster_RemovalRevokesTheCredentialAndThePlacements
// holds that deleting a person's instance, and uninstalling the
// connector, take the registration token, the keys, the issued token
// and the declarations with them, with the policy feed on, and that a
// reissued registration token spends the one before it.
func TestPersonalCluster_RemovalRevokesTheCredentialAndThePlacements(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	seedWithFeedOn(t, p)
	user := seedPerson(t, p)
	s := apppg.New(p)
	bots := botpg.New(p)
	installation, instance := personalInstance(t, s, user)
	svc := app.NewService(s, app.Config{TokenEndpoint: operator.NewTokenEndpoint(personalTokenURL, "")})

	// Reissue spends the earlier token.
	first, _, err := app.IssueRegistrationToken(ctx, s, instance.GRN)
	require.NoError(t, err)
	_, _, err = app.IssueRegistrationToken(ctx, s, instance.GRN)
	require.NoError(t, err)
	_, err = svc.Register(ctx, "192.0.2.2", first, nil)
	assert.ErrorIs(t, err, app.ErrRegistrationRefused, "the earlier token was spent by the reissue")

	private, token := registerPersonal(t, svc, s, instance.GRN)
	pending, _, err := app.IssueRegistrationToken(ctx, s, instance.GRN)
	require.NoError(t, err)
	_, _, err = bots.Declare(ctx, instance.GRN, "reviewer", object(t, "reviewer"))
	require.NoError(t, err)
	declarations := `SELECT count(*) FROM bot_declarations WHERE instance_grn = $1`
	require.Equal(t, 1, countRows(t, p, declarations, instance.GRN.String()))

	require.NoError(t, s.DeleteInstance(ctx, instance.GRN))

	assert.Zero(t, countRows(t, p, declarations, instance.GRN.String()), "the placements")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM instance_keys WHERE instance_grn = $1`, instance.GRN.String()), "the keys")
	_, err = s.ResolveToken(ctx, app.HashSecret(token.Value))
	assert.ErrorIs(t, err, app.ErrTokenInvalid, "the token issued before")
	_, err = svc.Register(ctx, "192.0.2.3", pending, nil)
	assert.ErrorIs(t, err, app.ErrRegistrationRefused, "the registration token held")
	_, err = svc.ExchangeAssertion(ctx, "192.0.2.3", instance.GRN,
		assertion(t, private, instance.GRN, personalTokenURL, freshJTI(t), time.Now()))
	assert.ErrorIs(t, err, operator.ErrClientInvalid, "an exchange for the removed instance")

	// Uninstalling takes the instances the same way.
	other, err := app.NewInstance(installation, user, app.DetailsPatch{})
	require.NoError(t, err)
	other, err = s.CreateInstance(ctx, other)
	require.NoError(t, err)
	_, otherToken := registerPersonal(t, svc, s, other.GRN)
	_, _, err = bots.Declare(ctx, other.GRN, "writer", object(t, "writer"))
	require.NoError(t, err)
	_, err = s.DeleteInstallation(ctx, installation.GRN)
	require.NoError(t, err)
	assert.Zero(t, countRows(t, p, declarations, other.GRN.String()))
	_, err = s.ResolveToken(ctx, app.HashSecret(otherToken.Value))
	assert.ErrorIs(t, err, app.ErrTokenInvalid)
}
