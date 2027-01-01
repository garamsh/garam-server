package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// The preview answers what deleting the organization would take. Each
// kind is given a different number of rows, so a field wired to the
// wrong count fails here rather than reading plausibly: integers
// of the same type are exactly what a mix-up hides in.
func TestGetOrgDeletionPreview_CountsEachKind(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := userGRNOf("owner-sub")
	orgGRN := orgGRNOf(slug)
	f.permit(permission{ownerGRN, org.ActionOrgDelete})

	ctx := testCtx(t)
	// 1 group, 2 projects, 3 invitations. Creating the org already
	// made the owner a member, so members reaches 2 with one more.
	require.NoError(t, f.orgs.CreateGroup(ctx, org.NewGroup(
		grn.New("root", org.ServiceTypeGroup, "g1"), "g1", orgGRN)))
	for _, id := range []string{"p1", "p2"} {
		require.NoError(t, f.orgs.CreateProject(ctx, org.NewProject(
			grn.New("root", org.ServiceTypeProject, id), id, orgGRN)))
	}
	for _, tok := range []string{"t1", "t2", "t3"} {
		require.NoError(t, f.orgs.CreateInvitation(ctx, org.NewInvitation(
			tok, orgGRN, org.RoleMember, ownerGRN, time.Now().Add(time.Hour))))
	}
	memberGRN := userGRNOf("member-sub")
	require.NoError(t, f.orgs.AddMember(ctx, org.NewMembership(orgGRN, memberGRN, org.RoleMember)))

	// 4 bots, 6 operators.
	for range 4 {
		g, err := bot.NewGRN(orgGRN)
		require.NoError(t, err)
		a, err := bot.New(g, orgGRN)
		require.NoError(t, err)
		require.NoError(t, f.bots.Create(ctx, a))
	}
	for _, id := range []string{"o1", "o2", "o3", "o4", "o5", "o6"} {
		registerOperator(t, f, slug, id)
	}

	// 9 installed apps, 10 instances.
	f.orgs.installations, f.orgs.instances = 9, 10

	// 8 policies. The policy service owns them and the relay returns the
	// whole list.
	relay := &storedPolicies{listed: make([]policyrelay.Policy, 8)}
	f.server.WithPolicyRelay(relay)

	rec := f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeBody[apigen.OrgDeletionPreview](t, rec)
	assert.Equal(t, []grn.GRN{orgGRN}, relay.listedFor, "the policies are read of the organization being deleted")

	assert.Equal(t, 1, body.Counts.Groups)
	assert.Equal(t, 2, body.Counts.Projects)
	assert.Equal(t, 2, body.Counts.Members)
	assert.Equal(t, 3, body.Counts.Invitations)
	assert.Equal(t, 8, body.Counts.Policies)
	assert.Equal(t, 4, body.Counts.Bots)
	assert.Equal(t, 6, body.Counts.Operators)
	assert.Equal(t, 9, *body.Counts.Installations)
	assert.Equal(t, 10, *body.Counts.Instances)
}

// deletionShown is the preview the caller is answered.
func deletionShown(t *testing.T, f *fixture, slug string, as *http.Cookie) apigen.OrgDeletionPreview {
	t.Helper()
	rec := f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", as)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.OrgDeletionPreview](t, rec)
}

// TestDeleteOrg_OnlyAsItWasShown holds that the preview names what a
// deletion reaches outside the organization, and that the deletion is
// refused with org.changed once that is not what the caller was shown
// (ADR-0422).
func TestDeleteOrg_OnlyAsItWasShown(t *testing.T) {
	f := newFixture(t)
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner, slug, instance, _ := declaringOrg(t, f)
	acme := orgGRNOf(slug)
	f.declare(t, instance, "mira", "mira")
	place, err := grn.Parse(instance)
	require.NoError(t, err)
	f.declared.silent = map[grn.GRN]bool{place: true}
	reports, notes := grn.New(slug, "app", "reports"), grn.New(slug, "app", "notes")
	f.orgs.installed = []org.InstalledApp{
		{App: notes, Name: "Notes", Organization: grn.Org("globex")},
		{App: reports, Name: "Reports", Organization: grn.Org("globex"), Bots: 2},
		{App: reports, Name: "Reports", Organization: grn.Org("initech"), Bots: 1},
	}
	attempt := func(query string) (int, string) {
		t.Helper()
		rec := f.do(t, "DELETE", "/orgs/"+slug+query, "", owner)
		if rec.Code == http.StatusNoContent {
			return rec.Code, ""
		}
		body := decodeBody[apigen.Error](t, rec)
		if body.Reason == nil {
			return rec.Code, ""
		}
		return rec.Code, *body.Reason
	}
	refused := func(query string) {
		t.Helper()
		status, reason := attempt(query)
		assert.Equal(t, http.StatusConflict, status)
		assert.Equal(t, "org.changed", reason)
	}

	shown := deletionShown(t, f, slug, owner)
	assert.Equal(t, []apigen.OrgDeletionApp{{Name: "Notes", Organizations: 1}, {Name: "Reports", Organizations: 2, BotsLeft: 3}}, shown.Apps)
	require.Len(t, shown.Clusters, 1)
	assert.Equal(t, 1, shown.Clusters[0].Bots)
	assert.False(t, shown.Clusters[0].Reachable)

	status, _ := attempt("?confirmation=nonsense")
	assert.Equal(t, http.StatusBadRequest, status)
	refused("")
	f.orgs.installed = f.orgs.installed[:2]
	refused("?confirmation=" + shown.Confirmation)
	f.orgs.installed = nil
	refused("") // The cluster that cannot be told was not shown.

	shown = deletionShown(t, f, slug, owner)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(acme, userGRNOf("member-sub"), org.RoleMember)))
	refused("?confirmation=" + shown.Confirmation)

	shown = deletionShown(t, f, slug, owner)
	status, _ = attempt("?confirmation=" + shown.Confirmation)
	assert.Equal(t, http.StatusNoContent, status)
	_, err = f.declared.GetDeclaration(testCtx(t), place, "mira")
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound, "what runs on the cluster was told to go")
}

// TestDeleteOrg_AsksTheRightAgainBeforeWhatItCannotGiveBack takes the
// owner's right away while their deletion runs, at each time it is asked:
// the organization is there afterwards.
func TestDeleteOrg_AsksTheRightAgainBeforeWhatItCannotGiveBack(t *testing.T) {
	for allowed, name := range []string{"before it began", "while the clusters delete", "while the apps end"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			asked := 0
			f.answers(func(q policydecision.Question) (bool, error) {
				if q.Action != org.ActionOrgDelete {
					return true, nil
				}
				asked++
				return asked <= allowed, nil
			})
			owner := f.sessionCookieFor(t, "owner-sub", "Owner")
			slug := createOrg(t, f, owner, "acme")

			rec := f.do(t, "DELETE", "/orgs/"+slug, "", owner)

			assert.Equal(t, http.StatusForbidden, rec.Code)
			_, err := f.orgs.GetOrg(testCtx(t), orgGRNOf(slug))
			assert.NoError(t, err)
		})
	}
}

// The preview is the delete's own permission, so a member who may read
// the organization still may not read what deleting it would take. The
// owner's 200 is the control: without it the 403 would hold for any
// reason at all, a missing org among them.
func TestGetOrgDeletionPreview_OwnerOnly(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	member := f.sessionCookieFor(t, "member-sub", "Member")
	slug := createOrg(t, f, owner, "acme")
	orgGRN := orgGRNOf(slug)
	ownerGRN := userGRNOf("owner-sub")
	memberGRN := userGRNOf("member-sub")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, memberGRN, org.RoleMember)))
	f.permit(
		permission{ownerGRN, org.ActionOrgDelete},
		permission{memberGRN, org.ActionOrgRead},
		permission{memberGRN, org.ActionOrgMemberList},
	)

	rec := f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", member)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "permission_denied", decodeBody[apigen.Error](t, rec).Kind)

	// The member can read the organization itself, so what refused the
	// preview is the delete permission and not the membership.
	rec = f.do(t, "GET", "/orgs/"+slug, "", member)
	require.Equal(t, http.StatusOK, rec.Code)

	f.server.WithPolicyRelay(&storedPolicies{})
	rec = f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", owner)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// An organization that does not exist is refused rather than answered
// with zeros. Zeros would read as an organization holding nothing,
// which is a different fact from there being no organization. The
// refusal is 403 and not 404 because membership is the precondition
// and a missing organization has no members, which is the answer a
// non-member gets too (ADR-0011).
//
// The organization that does exist is the control: it is previewed by
// the same caller in the same test, so the refusal above is the
// missing organization and not a permission the fixture never granted.
func TestGetOrgDeletionPreview_MissingOrgIsNotZero(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	ownerGRN := userGRNOf("owner-sub")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{ownerGRN, org.ActionOrgDelete})

	rec := f.do(t, "GET", "/orgs/nosuchorg/deletion-preview", "", owner)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "permission_denied", decodeBody[apigen.Error](t, rec).Kind)

	f.server.WithPolicyRelay(&storedPolicies{})
	rec = f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", owner)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// A zero in the preview means the organization holds none of that
// kind, and never that the caller may not see them. The delete does
// not consult a per-kind permission — the cascade takes every row
// whatever the caller could list — so a preview that filtered by one
// would under-report what the deletion destroys, which is the failure
// this operation exists to prevent.
//
// The caller here is permitted `iam:org.delete` and nothing else. The
// control is the bots route in the same test: it needs
// `iam:bot.read`, this caller is refused it, and the preview still
// counts the bots. Without that refusal the non-zero count would be
// consistent with the permission simply having been granted.
//
// The empty kind is asserted beside the counted ones, so both meanings
// of zero are read together rather than one standing for both.
func TestGetOrgDeletionPreview_ZeroMeansEmptyNotUnauthorized(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	orgGRN := orgGRNOf(slug)
	ownerGRN := userGRNOf("owner-sub")
	// Only the delete. No iam:bot.read, no iam:operator.read.
	f.permit(permission{ownerGRN, org.ActionOrgDelete})

	ctx := testCtx(t)
	registerOperator(t, f, slug, "op-unseen")
	botGRN, err := bot.NewGRN(orgGRN)
	require.NoError(t, err)
	a, err := bot.New(botGRN, orgGRN)
	require.NoError(t, err)
	require.NoError(t, f.bots.Create(ctx, a))

	// The control: this caller may not list bots.
	rec := f.do(t, "GET", "/orgs/"+slug+"/bots", "", owner)
	require.Equal(t, http.StatusForbidden, rec.Code,
		"the caller must genuinely lack iam:bot.read for the count below to prove anything")

	f.server.WithPolicyRelay(&storedPolicies{})
	rec = f.do(t, "GET", "/orgs/"+slug+"/deletion-preview", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeBody[apigen.OrgDeletionPreview](t, rec)

	// Counted although the caller may not list them: the delete takes
	// them regardless, so the preview names them regardless.
	assert.Equal(t, 1, body.Counts.Bots, "bots are counted without iam:bot.read")
	assert.Equal(t, 1, body.Counts.Operators)

	// A real zero, from an organization that holds none of these.
	assert.Zero(t, body.Counts.Groups, "zero here is nothing-there")
	assert.Zero(t, body.Counts.Projects)
	assert.Zero(t, body.Counts.Invitations)
	assert.Zero(t, body.Counts.Policies)
}
