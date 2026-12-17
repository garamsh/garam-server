package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/grn"
)

func publicApp(slug string, actions ...string) *app.App {
	return &app.App{GRN: grn.New(grn.RootOwner, app.AppType, slug), Slug: slug,
		Visibility: app.VisibilityPublic, RequestedActions: actions, Instances: app.InstancesMany}
}

func TestNewPersonalInstallation_IsNamedForThePersonAndOwnedByThem(t *testing.T) {
	ada := grn.New(grn.RootOwner, "user", "ada")

	installation, err := app.NewPersonalInstallation(ada, publicApp("garam-bot-connector"))

	require.NoError(t, err)
	assert.Equal(t, "grn:user-ada/iam/installation/garam-bot-connector", installation.GRN.String())
	assert.Equal(t, ada, installation.User)
	assert.Equal(t, ada, installation.Owner())
	assert.Equal(t, grn.GRN{}, installation.Organization)
	segment, err := installation.OwnerSegment()
	require.NoError(t, err)
	assert.Equal(t, "user-ada", segment)

	instance, err := app.NewInstance(installation, ada, app.DetailsPatch{})
	require.NoError(t, err)
	assert.Equal(t, ada, instance.User)
	assert.Equal(t, "user-ada", instance.GRN.Organization)
	want, err := app.PersonalInstanceGRN(ada, instance.GRN.Identifier)
	require.NoError(t, err)
	assert.Equal(t, want, instance.GRN)
	assert.True(t, app.IsInstanceGRN(instance.GRN))
}

func TestNewPersonalInstallation_RefusesWhatNoPolicyCouldDecide(t *testing.T) {
	ada := grn.New(grn.RootOwner, "user", "ada")
	private := publicApp("mine")
	private.Visibility = app.VisibilityPrivate
	retiring := publicApp("gone")
	retiring.Retiring = true
	automatic := publicApp("garam-default-cluster")
	automatic.AutomaticInstall = true

	for name, c := range map[string]struct {
		a    *app.App
		want error
	}{
		"private":   {private, app.ErrAppNotFound},
		"retiring":  {retiring, app.ErrAppNotFound},
		"automatic": {automatic, app.ErrAutomaticInstallation},
		"actions":   {publicApp("deployer", "iam:org.read"), app.ErrPersonalAppAsksActions},
	} {
		_, err := app.NewPersonalInstallation(ada, c.a)
		assert.ErrorIs(t, err, c.want, name)
	}
	_, err := app.NewPersonalInstallation(grn.New("acme", "org", "acme"), publicApp("x"))
	assert.Error(t, err, "an organization is no person")
}

// deletingStore records the installations deleted.
type deletingStore struct {
	app.Store
	deleted []grn.GRN
}

func (s *deletingStore) DeleteInstallation(_ context.Context, g grn.GRN) ([]grn.GRN, error) {
	s.deleted = append(s.deleted, g)
	return nil, nil
}

// TestUninstall_APersonsInstallationAsksNoPolicy holds that no policy
// names a person's installation, so uninstalling it purges none and
// withdrawing from it writes none.
func TestUninstall_APersonsInstallationAsksNoPolicy(t *testing.T) {
	ada := grn.New(grn.RootOwner, "user", "ada")
	installation, err := app.NewPersonalInstallation(ada, publicApp("garam-bot-connector"))
	require.NoError(t, err)
	store := &deletingStore{}
	policies := &recordingPolicies{}

	_, err = app.Lifecycle{Store: store, Policies: policies}.Uninstall(context.Background(), ada, installation)

	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{installation.GRN}, store.deleted)
	assert.Empty(t, policies.purged)
}
