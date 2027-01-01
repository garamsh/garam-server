package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// keptFake keeps secrets and their answers in memory.
type keptFake struct {
	keptsecret.Store
	secrets []keptsecret.Secret
	answers map[string]string
}

func (k *keptFake) keep(slug string, person grn.GRN, op keptsecret.Operation, of, answer string) string {
	id := "00000000-0000-4000-8000-00000000000" + string(rune('1'+len(k.secrets)))
	k.secrets = append(k.secrets, keptsecret.Secret{ID: id, Org: orgGRNOf(slug), For: person,
		Bot: grn.New(slug, "bot", "helper"), Operation: op, Of: of})
	k.answers[id] = answer
	return id
}

func (k *keptFake) Waiting(_ context.Context, o, person grn.GRN) ([]keptsecret.Secret, error) {
	var out []keptsecret.Secret
	for _, one := range k.secrets {
		if one.Org == o && one.For == person {
			out = append(out, one)
		}
	}
	return out, nil
}

func (k *keptFake) Find(ctx context.Context, o, person grn.GRN, id string) (keptsecret.Secret, error) {
	waiting, _ := k.Waiting(ctx, o, person)
	i := slices.IndexFunc(waiting, func(one keptsecret.Secret) bool { return one.ID == id })
	if i < 0 {
		return keptsecret.Secret{}, keptsecret.ErrNotFound
	}
	return waiting[i], nil
}

func (k *keptFake) Read(ctx context.Context, o, person grn.GRN, id string) ([]byte, error) {
	if _, err := k.Find(ctx, o, person, id); err != nil {
		return nil, err
	}
	return []byte(k.answers[id]), nil
}

func (k *keptFake) Take(ctx context.Context, o, person grn.GRN, id string) ([]byte, error) {
	answer, err := k.Read(ctx, o, person, id)
	if err == nil {
		k.secrets = slices.DeleteFunc(k.secrets, func(one keptsecret.Secret) bool { return one.ID == id })
	}
	return answer, err
}

type keptRoutes struct {
	f             *fixture
	kept          *keptFake
	slug          string
	owner, member *http.Cookie
	// refused are the actions nobody is allowed.
	refused map[string]bool
	// unprobed are the actions of the questions whose refusal would be
	// recorded.
	unprobed []string
}

func newKeptRoutes(t *testing.T) *keptRoutes {
	t.Helper()
	k := &keptRoutes{f: newFixture(t), kept: &keptFake{answers: map[string]string{}}, refused: map[string]bool{}}
	k.f.server.WithKeptSecrets(k.kept)
	decide := func(ctx context.Context, q policydecision.Question) policydecision.Decision {
		if !policydecision.IsProbe(ctx) {
			k.unprobed = append(k.unprobed, q.Action)
		}
		return policydecision.Decision{Allowed: !k.refused[q.Action]}
	}
	k.f.decisions.EXPECT().Evaluate(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, q policydecision.Question) (policydecision.Decision, error) {
			return decide(ctx, q), nil
		}).Maybe()
	k.f.decisions.EXPECT().Evaluations(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
			out := make([]policydecision.Decision, len(qs))
			for i, q := range qs {
				out[i] = decide(ctx, q)
			}
			return out, nil
		}).Maybe()
	k.f.authority.EXPECT().CurrentGrant(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, operator.ErrGrantNotFound).Maybe()
	k.owner = k.f.sessionCookieFor(t, "owner-sub", "Owner")
	k.slug = createOrg(t, k.f, k.owner, "acme")
	k.member = k.f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, k.f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(k.slug), userGRNOf("member-sub"), org.RoleMember)))
	return k
}

func (k *keptRoutes) take(t *testing.T, id string, who *http.Cookie) int {
	t.Helper()
	return k.f.do(t, "POST", "/orgs/"+k.slug+"/kept-secrets/"+id+"/take", "", who).Code
}

func answerJSON(t *testing.T, a apigen.TakenKeptSecret) string {
	t.Helper()
	b, err := json.Marshal(a)
	require.NoError(t, err)
	return string(b)
}

// invite keeps for the owner the answer of an invitation to role that
// the organization holds, and answers its id and the invitation.
func (k *keptRoutes) invite(t *testing.T, role org.Role) (string, *org.Invitation) {
	t.Helper()
	token, err := org.NewInvitationToken()
	require.NoError(t, err)
	inv := org.NewInvitation(token, orgGRNOf(k.slug), role, userGRNOf("owner-sub"), time.Now().UTC().Add(time.Hour))
	require.NoError(t, k.f.orgs.CreateInvitation(testCtx(t), inv))
	id := k.kept.keep(k.slug, userGRNOf("owner-sub"), keptsecret.CreateInvitation,
		"grn:"+k.slug+"//invitation/one", answerJSON(t, apigen.TakenKeptSecret{
			Invitation: &apigen.Invitation{Role: apigen.Role(role), Token: &inv.Token},
		}))
	return id, inv
}

// listed is the ids the owner is shown.
func (k *keptRoutes) listed(t *testing.T) []string {
	t.Helper()
	rec := k.f.do(t, "GET", "/orgs/"+k.slug+"/kept-secrets", "", k.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ids := []string{}
	for _, one := range decodeBody[apigen.KeptSecretList](t, rec).Secrets {
		ids = append(ids, one.Id.String())
	}
	return ids
}

func TestKeptSecrets_AreListedAndTakenOnceByWhomTheyWaitFor(t *testing.T) {
	k := newKeptRoutes(t)
	id, inv := k.invite(t, org.RoleMember)
	list := "/orgs/" + k.slug + "/kept-secrets"

	k.unprobed = nil
	rec := k.f.do(t, "GET", list, "", k.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), inv.Token, "the list holds no secret")
	assert.Empty(t, k.unprobed, "naming a line refuses the reader nothing")
	listed := decodeBody[apigen.KeptSecretList](t, rec).Secrets
	require.Len(t, listed, 1)
	assert.Equal(t, "grn:"+k.slug+"//invitation/one", listed[0].Of.Grn)
	assert.Empty(t, decodeBody[apigen.KeptSecretList](t, k.f.do(t, "GET", list, "", k.member)).Secrets)

	assert.Equal(t, http.StatusNotFound, k.take(t, id, k.member), "it waits for another")
	assert.Equal(t, http.StatusUnauthorized, k.f.do(t, "GET", list, "").Code)
	outsider := k.f.sessionCookieFor(t, "outsider-sub", "Outsider")
	assert.Equal(t, http.StatusForbidden, k.f.do(t, "GET", list, "", outsider).Code, "not a member")

	rec = k.f.do(t, "POST", list+"/"+id+"/take", "", k.owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	taken := decodeBody[apigen.TakenKeptSecret](t, rec)
	assert.Equal(t, apigen.KeptSecretCreateInvitation, taken.Operation)
	assert.Equal(t, inv.Token, *taken.Invitation.Token)
	assert.Equal(t, http.StatusNotFound, k.take(t, id, k.owner))
}

func TestKeptSecrets_AnInvitationIsTakenByWhoMayStillMakeIt(t *testing.T) {
	k := newKeptRoutes(t)
	plain, _ := k.invite(t, org.RoleMember)
	above, _ := k.invite(t, org.RoleAdmin)

	k.refused[org.ActionOrgInvitationManage] = true
	assert.Equal(t, http.StatusForbidden, k.take(t, plain, k.owner))
	k.refused = map[string]bool{org.ActionOrgUpdate: true}
	assert.Equal(t, http.StatusForbidden, k.take(t, above, k.owner), "to more than a member")
	assert.Len(t, k.kept.secrets, 2, "what is refused stays kept")
	assert.Equal(t, http.StatusOK, k.take(t, plain, k.owner))
	k.refused = map[string]bool{}
	assert.Equal(t, http.StatusOK, k.take(t, above, k.owner))
}

func TestKeptSecrets_AnOperatorsKeyIsTakenByWhoMayStillIssueIt(t *testing.T) {
	k := newKeptRoutes(t)
	operators := "/orgs/" + k.slug + "/operators"
	require.Equal(t, http.StatusCreated, k.f.do(t, "POST", operators, `{"identifier":"controller"}`, k.owner).Code)
	issue := func() apigen.IssuedOperatorKey {
		rec := k.f.do(t, "POST", operators+"/controller/keys", `{"rotation":"planned"}`, k.owner)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		return decodeBody[apigen.IssuedOperatorKey](t, rec)
	}
	issued := issue()
	keep := func() string {
		return k.kept.keep(k.slug, userGRNOf("owner-sub"), keptsecret.IssueOperatorKey,
			grn.New(k.slug, "operator", "controller").String(),
			answerJSON(t, apigen.TakenKeptSecret{OperatorKey: &issued}))
	}
	first, second, third := keep(), keep(), keep()

	k.refused[org.ActionOperatorReissue] = true
	k.refused[org.ActionOperatorRegister] = true
	assert.Equal(t, http.StatusForbidden, k.take(t, first, k.owner))
	delete(k.refused, org.ActionOperatorRegister)
	assert.Equal(t, http.StatusOK, k.take(t, first, k.owner), "registering issues a first key")
	delete(k.refused, org.ActionOperatorReissue)
	issue()
	k.refused[org.ActionOperatorReissue] = true
	assert.Equal(t, http.StatusForbidden, k.take(t, second, k.owner), "registering issues no other key")
	delete(k.refused, org.ActionOperatorReissue)
	assert.Equal(t, http.StatusOK, k.take(t, second, k.owner))
	k.refused[org.ActionPermitWrite], k.f.policies.naming = true, unreadable
	assert.Equal(t, http.StatusForbidden, k.take(t, third, k.owner), "what the operator holds")
	delete(k.refused, org.ActionPermitWrite)
	k.f.policies.naming = nil

	assert.Equal(t, []string{third}, k.listed(t))
	revoked := k.f.do(t, "DELETE", operators+"/controller/keys/"+issued.Key.Kid, "", k.owner)
	require.Equal(t, http.StatusNoContent, revoked.Code, revoked.Body.String())
	assert.Empty(t, k.listed(t), "a withdrawn key opens nothing")
	assert.Equal(t, http.StatusNotFound, k.take(t, third, k.owner))
}

func TestKeptSecrets_AnInstancesTokenIsTakenByWhoMayStillHaveOneMade(t *testing.T) {
	k := newKeptRoutes(t)
	installConnector(t, k.f, k.slug, k.owner)
	instances := connectorPath(k.slug) + "/instances"
	rec := k.f.do(t, "POST", instances, `{}`, k.owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	of := created.Instance.Grn
	keep := func(op keptsecret.Operation, token apigen.InstanceRegistrationToken) string {
		a := apigen.TakenKeptSecret{RegistrationToken: &token}
		if op == keptsecret.CreateInstance {
			a.Instance = &created.Instance
		}
		return k.kept.keep(k.slug, userGRNOf("owner-sub"), op, of, answerJSON(t, a))
	}
	for _, tc := range []struct {
		op     keptsecret.Operation
		action string
	}{
		{keptsecret.CreateInstance, org.ActionInstanceRegister},
		{keptsecret.ReissueInstanceRegistrationToken, org.ActionInstanceReissue},
	} {
		id := keep(tc.op, created.Registration)
		k.refused[tc.action] = true
		assert.Equal(t, http.StatusForbidden, k.take(t, id, k.owner), tc.op)
		delete(k.refused, tc.action)
		k.refused[org.ActionPermitWrite], k.f.policies.naming = true, unreadable
		assert.Equal(t, http.StatusForbidden, k.take(t, id, k.owner), "what the instance holds")
		delete(k.refused, org.ActionPermitWrite)
		k.f.policies.naming = nil
		assert.Equal(t, http.StatusOK, k.take(t, id, k.owner), tc.op)
	}

	stale := keep(keptsecret.CreateInstance, created.Registration)
	assert.Equal(t, []string{stale}, k.listed(t))
	again := k.f.do(t, "POST", instances+"/"+path.Base(of)+"/registration-token", "", k.owner)
	require.Equal(t, http.StatusCreated, again.Code, again.Body.String())
	assert.Empty(t, k.listed(t), "a replaced token opens nothing")
	assert.Equal(t, http.StatusNotFound, k.take(t, stale, k.owner))
}

func TestKeptSecrets_ARevokedOrSpentInvitationIsGone(t *testing.T) {
	k := newKeptRoutes(t)
	revoked, inv := k.invite(t, org.RoleMember)
	spent, other := k.invite(t, org.RoleMember)
	assert.Len(t, k.listed(t), 2)

	require.NoError(t, k.f.orgs.RevokeInvitation(testCtx(t), inv.Organization, inv.ID))
	assert.Equal(t, []string{spent}, k.listed(t))
	assert.Equal(t, http.StatusNotFound, k.take(t, revoked, k.owner))

	other.AcceptedAt = time.Now().UTC()
	assert.Empty(t, k.listed(t))
	assert.Equal(t, http.StatusNotFound, k.take(t, spent, k.owner))
	assert.Len(t, k.kept.secrets, 2, "nothing was taken")
}

func TestKeptSecrets_AnAnswerOfTheWrongShapeIsNotDeleted(t *testing.T) {
	k := newKeptRoutes(t)
	_, inv := k.invite(t, org.RoleMember)
	for _, tc := range []struct {
		op     keptsecret.Operation
		answer string
	}{
		{keptsecret.CreateInvitation, `{}`},
		{keptsecret.IssueOperatorKey, `{"operatorKey":{"key":{"kid":"k"}}}`},
		// What createInstance's own route answers is not what is kept.
		{keptsecret.CreateInstance, `{"instance":{},"registration":{"registrationToken":"t"}}`},
		{keptsecret.ReissueInstanceRegistrationToken, `{"registrationToken":{}}`},
	} {
		id := k.kept.keep(k.slug, userGRNOf("owner-sub"), tc.op, inv.Organization.String(), tc.answer)
		assert.Equal(t, http.StatusInternalServerError, k.take(t, id, k.owner), tc.op)
		assert.True(t, slices.ContainsFunc(k.kept.secrets, func(one keptsecret.Secret) bool { return one.ID == id }), tc.op)
	}
}

func TestKeptSecrets_ASuspendedMemberIsShownAndGivenNothing(t *testing.T) {
	k := newKeptRoutes(t)
	token, err := org.NewInvitationToken()
	require.NoError(t, err)
	inv := org.NewInvitation(token, orgGRNOf(k.slug), org.RoleMember, userGRNOf("owner-sub"), time.Now().UTC().Add(time.Hour))
	require.NoError(t, k.f.orgs.CreateInvitation(testCtx(t), inv))
	id := k.kept.keep(k.slug, userGRNOf("member-sub"), keptsecret.CreateInvitation, "grn:"+k.slug+"//invitation/one",
		answerJSON(t, apigen.TakenKeptSecret{Invitation: &apigen.Invitation{Role: apigen.Role(org.RoleMember), Token: &inv.Token}}))
	list := "/orgs/" + k.slug + "/kept-secrets"
	require.Equal(t, http.StatusOK, k.f.do(t, "GET", list, "", k.member).Code)

	_, err = k.f.orgs.SuspendMember(testCtx(t), orgGRNOf(k.slug), userGRNOf("member-sub"), "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, k.f.do(t, "GET", list, "", k.member).Code)
	assert.Equal(t, http.StatusForbidden, k.take(t, id, k.member))

	require.NoError(t, k.f.orgs.RemoveMember(testCtx(t), orgGRNOf(k.slug), userGRNOf("member-sub"), ""))
	assert.Equal(t, http.StatusForbidden, k.f.do(t, "GET", list, "", k.member).Code, "one who left")
	assert.Equal(t, http.StatusForbidden, k.take(t, id, k.member))
	assert.Len(t, k.kept.secrets, 1)
}

func TestKeptSecrets_ADelegatedTokenReachesNeitherRoute(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	kept := &keptFake{answers: map[string]string{}}
	d.f.server.WithKeptSecrets(kept)
	id := kept.keep(d.slug, userGRNOf("member-sub"), keptsecret.CreateInvitation, "grn:"+d.slug+"//invitation/one", `{}`)
	list := "/orgs/" + d.slug + "/kept-secrets"

	assert.Equal(t, http.StatusUnauthorized, d.send(t, "GET", list, "", d.issue(t), d.proving).Code)
	assert.Equal(t, http.StatusUnauthorized, d.send(t, "POST", list+"/"+id+"/take", "", d.issue(t), d.proving).Code)
	assert.Len(t, kept.secrets, 1)
}

func TestKeptSecrets_AreUnavailableWhereNothingKeepsThem(t *testing.T) {
	f := newFixture(t)
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	assert.Equal(t, http.StatusServiceUnavailable,
		f.do(t, "GET", "/orgs/"+slug+"/kept-secrets", "", owner).Code)
}
