package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// goneInstallationStore answers every read of an installation as the
// store does once the installation was deleted.
type goneInstallationStore struct{ app.Store }

func (goneInstallationStore) GetInstallation(context.Context, grn.GRN) (*app.Installation, error) {
	return nil, app.ErrInstallationNotFound
}

// presentInstallationStore answers every read of an installation with
// the installation.
type presentInstallationStore struct {
	app.Store
	installation *app.Installation
}

func (s presentInstallationStore) GetInstallation(context.Context, grn.GRN) (*app.Installation, error) {
	return s.installation, nil
}

// recordingPolicies records what the lifecycle writes and purges.
type recordingPolicies struct {
	policyrelay.Service
	created, activated int
	purged             [][]grn.GRN
	keepsNaming        bool
}

func (p *recordingPolicies) Create(context.Context, policyrelay.Write, string, policyrelay.Body) error {
	p.created++
	return nil
}

func (p *recordingPolicies) Activate(context.Context, policyrelay.Write) error {
	p.activated++
	return nil
}

func (p *recordingPolicies) Purge(_ context.Context, purge policyrelay.Purge) ([]string, error) {
	p.purged = append(p.purged, purge.Entities)
	p.keepsNaming = purge.KeepsNaming
	return nil, nil
}

func grantedInstallation(t *testing.T) (*app.Installation, []app.Grant) {
	t.Helper()
	acme := grn.Org("acme")
	deployer := &app.App{GRN: grn.New("globex", app.AppType, "deployer"), Slug: "deployer",
		Visibility: app.VisibilityPublic, RequestedActions: []string{"iam:org.read"}}
	installation, err := app.NewInstallation(acme, deployer, grn.New("acme", "user", "ada"), app.Scope{})
	require.NoError(t, err)
	grants, err := installation.Grants(deployer, declared)
	require.NoError(t, err)
	require.NotEmpty(t, grants)
	return installation, grants
}

// TestGrantInstallation_PurgesGrantsWrittenForAnInstallationDeletedMeanwhile
// holds that an install racing the deletion of its app leaves no permit
// behind: the purge of the deletion ran before the grants, so the
// install purges them itself.
func TestGrantInstallation_PurgesGrantsWrittenForAnInstallationDeletedMeanwhile(t *testing.T) {
	installation, grants := grantedInstallation(t)
	policies := &recordingPolicies{}
	l := app.Lifecycle{Store: goneInstallationStore{}, Policies: policies}

	err := l.GrantInstallation(context.Background(), installation.CreatedBy, installation, grants, false)

	assert.ErrorIs(t, err, app.ErrInstallationNotFound)
	assert.Equal(t, len(grants), policies.created)
	assert.Equal(t, [][]grn.GRN{{installation.GRN}}, policies.purged)
	assert.True(t, policies.keepsNaming, "the installation is gone already, so no guardrail is judged")
}

// TestGrantInstallation_KeepsGrantsOfAnInstallationThatStands holds the
// other side: nothing is purged while the installation is there.
func TestGrantInstallation_KeepsGrantsOfAnInstallationThatStands(t *testing.T) {
	installation, grants := grantedInstallation(t)
	policies := &recordingPolicies{}
	l := app.Lifecycle{Store: presentInstallationStore{installation: installation}, Policies: policies}

	err := l.GrantInstallation(context.Background(), installation.CreatedBy, installation, grants, false)

	require.NoError(t, err)
	assert.Equal(t, len(grants), policies.activated)
	assert.Empty(t, policies.purged)
}

// stoppingStore fails the deletion of an installation, where fails is
// set.
type stoppingStore struct {
	app.Store
	fails error
}

func (stoppingStore) ListInstances(context.Context, grn.GRN) ([]*app.Instance, error) {
	return nil, nil
}

func (s stoppingStore) DeleteInstallation(context.Context, grn.GRN, app.Ending) ([]grn.GRN, error) {
	return nil, s.fails
}

// endingPolicies answers a purge with removed and err, after leave.
type endingPolicies struct {
	policyrelay.Service
	removed []string
	err     error
	leave   func()
	changes []string
}

func (p *endingPolicies) Purge(_ context.Context, purge policyrelay.Purge) ([]string, error) {
	p.changes = append(p.changes, purge.Change)
	p.leave()
	return p.removed, p.err
}

// TestUninstall_StoppedPartWayIsRecordedWherePoliciesMayBeGone holds
// that an uninstall records that it stopped where its purge took
// policies, or where the request ended before the purge answered, and
// nowhere else; its first purge alone draws a number (ADR-0473
// decision 9).
func TestUninstall_StoppedPartWayIsRecordedWherePoliciesMayBeGone(t *testing.T) {
	down := errorx.New(errorx.KindUnavailable, "down")
	for _, tt := range []struct {
		name       string
		removed    []string
		purge      error
		deletion   error
		left       bool
		unfinished bool
	}{
		{name: "done", removed: []string{"p1"}},
		{name: "deletion fails", removed: []string{"p1"}, deletion: down, unfinished: true},
		{name: "deletion fails with nothing taken", deletion: down},
		{name: "purge fails", purge: down},
		{name: "request ends in the purge", purge: down, left: true, unfinished: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			installation, _ := grantedInstallation(t)
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			policies := &endingPolicies{removed: tt.removed, err: tt.purge, leave: func() {
				if tt.left {
					leave()
				}
			}}
			unfinished := false
			l := app.Lifecycle{
				Store: stoppingStore{fails: tt.deletion}, Policies: policies,
				ChangeNumber: func(context.Context, grn.GRN) (string, error) { return "7", nil },
				DrawNumber:   func(context.Context, grn.GRN) (string, error) { return "9", nil },
				Unfinished:   func(context.Context, *app.Installation) { unfinished = true },
			}

			_, err := l.Uninstall(ctx, app.DeploymentActor, installation)

			assert.Equal(t, tt.purge != nil || tt.deletion != nil, err != nil, "%v", err)
			assert.Equal(t, tt.unfinished, unfinished)
			want := []string{"9"}
			if err == nil {
				want = append(want, "7")
			}
			assert.Equal(t, want, policies.changes)
		})
	}
}

// deletingStore holds one app with one installation, and deletes both.
type deletingStore struct {
	stoppingStore
	app          *app.App
	installation *app.Installation
}

func (s deletingStore) ChangeApp(context.Context, grn.GRN, bool, func(*app.App) error) (*app.App, error) {
	return s.app, nil
}

func (s deletingStore) ListAppInstallations(context.Context, grn.GRN) ([]*app.Installation, error) {
	return []*app.Installation{s.installation}, nil
}

func (deletingStore) DeleteApp(context.Context, grn.GRN) error { return nil }

// namingPolicies records what each purge says of a guardrail that only
// names what goes.
type namingPolicies struct {
	policyrelay.Service
	keeps []bool
}

func (p *namingPolicies) Purge(_ context.Context, purge policyrelay.Purge) ([]string, error) {
	p.keeps = append(p.keeps, purge.KeepsNaming)
	return nil, nil
}

// TestLifecycle_AnotherOrganizationsAppEndingLeavesWhatNamesIt holds
// ADR-0473 decision 5's purge: the first purge of an ending judges a
// guardrail that names what goes, unless another organization's app is
// what ends it, and the purge after the deletion judges none.
func TestLifecycle_AnotherOrganizationsAppEndingLeavesWhatNamesIt(t *testing.T) {
	theirs, _ := grantedInstallation(t)
	ada := grn.New("acme", "user", "ada")
	ours := *theirs
	ours.App = grn.New("acme", app.AppType, "deployer")
	for _, tt := range []struct {
		name         string
		installation *app.Installation
		ownerDeletes bool
		command      bool
		want         []bool
	}{
		{name: "an organization uninstalls", installation: theirs, want: []bool{false, true}},
		{name: "another owner deletes", installation: theirs, ownerDeletes: true, want: []bool{true, true}},
		{name: "the organization deletes its own", installation: &ours, ownerDeletes: true, want: []bool{false, true}},
		{name: "a server command deletes", installation: &ours, ownerDeletes: true, command: true, want: []bool{true, true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			policies := &namingPolicies{}
			owned := &app.App{GRN: tt.installation.App}
			l := app.Lifecycle{
				Store:    deletingStore{app: owned, installation: tt.installation},
				Policies: policies,
			}
			actor := ada
			if tt.command {
				actor = app.DeploymentActor
			}
			var err error
			if tt.ownerDeletes {
				_, err = l.Delete(t.Context(), actor, owned)
			} else {
				_, err = l.Uninstall(t.Context(), actor, tt.installation)
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, policies.keeps)
		})
	}
}

// A purge refused by a guardrail says which, and asking again once it is
// lifted ends what was left.
func TestLifecycle_ADeletionAGuardrailStoppedEndsWhenAskedAgain(t *testing.T) {
	installation, _ := grantedInstallation(t)
	ada := grn.New("acme", "user", "ada")
	installation.App = grn.New("acme", app.AppType, "deployer")
	owned := &app.App{GRN: installation.App}
	refused := errorx.New(errorx.KindPermissionDenied, "guardrail grn:acme/iam/policy/names-it: ada is denied")
	policies := &refusingPolicies{refusal: refused}
	l := app.Lifecycle{Store: deletingStore{app: owned, installation: installation}, Policies: policies}

	_, err := l.Delete(t.Context(), ada, owned)
	require.ErrorIs(t, err, refused)
	assert.Contains(t, err.Error(), "grn:acme/iam/policy/names-it")

	policies.refusal = nil
	removed, err := l.Delete(t.Context(), ada, owned)
	require.NoError(t, err)
	assert.Len(t, removed, 1)
}

// refusingPolicies refuses each purge while refusal is set.
type refusingPolicies struct {
	policyrelay.Service
	refusal error
}

func (p *refusingPolicies) Purge(context.Context, policyrelay.Purge) ([]string, error) {
	return nil, p.refusal
}
