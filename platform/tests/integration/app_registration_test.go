package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	identitypg "github.com/garamsh/garam-server/platform/internal/identity/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// registered registers an app of acme under slug, with acme and globex
// held.
func registered(t *testing.T, p *pgxpool.Pool, slug string) (*apppg.Store, *app.App) {
	t.Helper()
	orgs := orgpg.New(p)
	require.NoError(t, orgs.CreateOrg(t.Context(), org.NewOrganization(orgRootGRN("acme"), "acme")))
	require.NoError(t, orgs.CreateOrg(t.Context(), org.NewOrganization(orgRootGRN("globex"), "globex")))
	a, err := app.NewApp(orgRootGRN("acme"),
		app.Registration{Slug: slug, Name: "Reports", Instances: app.InstancesOne}, grn.Actions())
	require.NoError(t, err)
	s := apppg.New(p)
	created, err := s.CreateApp(t.Context(), a)
	require.NoError(t, err)
	return s, created
}

func install(t *testing.T, s *apppg.Store, orgSlug string, a *app.App) *app.Installation {
	t.Helper()
	i, err := app.NewInstallation(orgRootGRN(orgSlug), a, grn.New(orgSlug, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	created, err := s.CreateInstallation(t.Context(), i)
	require.NoError(t, err)
	return created
}

// TestAppRegistrationStore_HoldsSlugsReviewsAndPublication holds the
// records' rules in the tables: a review is stored and read back, a
// public app another organization installed is not made private unless
// forced, and a deleted app's slug stays taken.
func TestAppRegistrationStore_HoldsSlugsReviewsAndPublication(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s, a := registered(t, p, "reports")
	public, private := app.VisibilityPublic, app.VisibilityPrivate
	to := func(v app.Visibility) func(*app.App) error {
		return func(held *app.App) error { return held.Apply(app.Change{Visibility: &v}, grn.Actions()) }
	}

	pending, err := s.ChangeApp(ctx, a.GRN, false, to(public))
	require.NoError(t, err)
	read, err := s.GetApp(ctx, a.GRN)
	require.NoError(t, err)
	require.NotNil(t, read.Review)
	assert.Equal(t, pending.Review.Number, read.Review.Number)

	_, err = s.ChangeApp(ctx, a.GRN, false, func(held *app.App) error { return held.Approve(pending.Review.Number) })
	require.NoError(t, err)
	approved, err := s.GetApp(ctx, a.GRN)
	require.NoError(t, err)
	elsewhere := install(t, s, "globex", approved)

	_, err = s.ChangeApp(ctx, a.GRN, false, to(private))
	assert.ErrorIs(t, err, app.ErrInstalledElsewhere)
	_, err = s.ChangeApp(ctx, a.GRN, true, to(private))
	require.NoError(t, err)

	retired, err := s.ChangeApp(ctx, a.GRN, true, (*app.App).Retire)
	require.NoError(t, err)
	late, err := app.NewInstallation(orgRootGRN("acme"), approved, grn.New("acme", "user", "ada"), app.Scope{})
	require.NoError(t, err)
	_, err = s.CreateInstallation(ctx, late)
	assert.ErrorIs(t, err, app.ErrAppNotFound, "read as retiring under the lock")
	assert.True(t, retired.Retiring)

	// As Lifecycle.Delete does: each installation ends under the lock of
	// its own organization, and no new one lands on a retired app.
	_, err = s.DeleteInstallation(ctx, elsewhere.GRN, app.EndedAppDeleted)
	require.NoError(t, err)
	require.NoError(t, s.DeleteApp(ctx, a.GRN))
	_, err = s.CreateApp(ctx, a)
	assert.ErrorIs(t, err, app.ErrSlugTaken)
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM installations WHERE app_grn = $1", a.GRN.String()))
}

// TestAppKeyExchange_IsRefusedOnceTheKeyOrTheAppIsGone holds ADR-0192
// decision 5 for a registered app: a key its owner set exchanges for an
// installation's token, and withdrawing the key or deleting the app
// refuses the token on the next resolution.
func TestAppKeyExchange_IsRefusedOnceTheKeyOrTheAppIsGone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s, a := registered(t, p, "reports")
	installation := install(t, s, "acme", a)
	const issuer = "https://issuer.example"
	store := identitypg.New(p)
	principals := identity.NewPrincipals(identity.PrincipalsConfig{Issuer: issuer, Admitter: store, AppKeys: store})

	private, err := rsa.GenerateKey(rand.Reader, 3072)
	require.NoError(t, err)
	raw, err := json.Marshal(jose.JSONWebKey{Key: &private.PublicKey})
	require.NoError(t, err)
	public, err := app.ParsePublicJWK(raw)
	require.NoError(t, err)

	exchangeAs := func(client *app.Installation) (identity.InstallationToken, error) {
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: private},
			(&jose.SignerOptions{}).WithType("client-authentication+jwt").WithHeader("kid", public.KID()))
		require.NoError(t, err)
		id := client.GRN.String()
		now := time.Now()
		payload, err := json.Marshal(map[string]any{"iss": id, "sub": id, "aud": issuer,
			"jti": uuid.NewString(), "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()})
		require.NoError(t, err)
		signed, err := signer.Sign(payload)
		require.NoError(t, err)
		compact, err := signed.CompactSerialize()
		require.NoError(t, err)
		return principals.ExchangeAppKey(ctx, id, compact)
	}
	exchange := func() (identity.InstallationToken, error) { return exchangeAs(installation) }

	_, err = exchange()
	require.ErrorIs(t, err, operator.ErrClientInvalid, "no key set")
	added, err := s.AddAppKey(ctx, a.GRN, public)
	require.NoError(t, err)

	token, err := exchange()
	require.NoError(t, err)
	got, err := principals.ResolveInstallationToken(ctx, token.Value)
	require.NoError(t, err)
	assert.Equal(t, installation.GRN, got)

	other, err := app.NewApp(orgRootGRN("acme"),
		app.Registration{Slug: "search", Name: "Search", Instances: app.InstancesOne}, grn.Actions())
	require.NoError(t, err)
	other, err = s.CreateApp(ctx, other)
	require.NoError(t, err)
	foreign := install(t, s, "acme", other)
	_, err = exchangeAs(foreign)
	assert.ErrorIs(t, err, operator.ErrClientInvalid, "another app's key")

	execSQL(t, p, "UPDATE installations SET revoked_at = now() WHERE grn = '"+installation.GRN.String()+"'")
	_, err = principals.ResolveInstallationToken(ctx, token.Value)
	assert.ErrorIs(t, err, app.ErrTokenInvalid, "the installation revoked")
	_, err = exchange()
	assert.ErrorIs(t, err, operator.ErrClientInvalid, "the installation revoked")
	execSQL(t, p, "UPDATE installations SET revoked_at = NULL WHERE grn = '"+installation.GRN.String()+"'")

	_, err = s.DeleteInstallation(ctx, installation.GRN, app.EndedByItsOrganization)
	require.NoError(t, err)
	_, err = principals.ResolveInstallationToken(ctx, token.Value)
	assert.ErrorIs(t, err, app.ErrTokenInvalid, "the app uninstalled")
	installation = install(t, s, "acme", a)
	token, err = exchange()
	require.NoError(t, err)

	require.NoError(t, s.DeleteAppKey(ctx, a.GRN, added.KID))
	_, err = principals.ResolveInstallationToken(ctx, token.Value)
	assert.ErrorIs(t, err, app.ErrTokenInvalid, "the key withdrawn")

	_, err = s.AddAppKey(ctx, a.GRN, public)
	require.NoError(t, err)
	token, err = exchange()
	require.NoError(t, err)
	require.NoError(t, s.DeleteApp(ctx, a.GRN))
	_, err = principals.ResolveInstallationToken(ctx, token.Value)
	assert.ErrorIs(t, err, app.ErrTokenInvalid, "the app deleted")
}

// TestMigration000099_KeepsEverySlugAndEveryInstalledGrant applies
// 000099 over an installation: the apps' slugs are taken and the
// installation has accepted what its app requested.
func TestMigration000099_KeepsEverySlugAndEveryInstalledGrant(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000099_apps")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(98))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	root := orgRootGRN("aged").String()
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'aged', now(), now())", root)
	execSQL(t, p, "UPDATE apps SET requested_actions = '{iam:org.read}' WHERE slug = 'cowork'")
	execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ('grn:aged/iam/installation/cowork', $1, 'grn:root/iam/app/cowork',
		'organization', 'grn:root/iam/app/cowork', now())`, root)

	require.NoError(t, m.Migrate(99))
	assert.Equal(t, countRows(t, p, "SELECT count(*) FROM apps"), countRows(t, p, "SELECT count(*) FROM app_slugs"))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM installations
		WHERE grn = 'grn:aged/iam/installation/cowork' AND accepted_actions = '{iam:org.read}'`))

	require.NoError(t, m.Migrate(98), "000099 rolls back")
}
