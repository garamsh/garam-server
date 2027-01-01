package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// checksBody is a request asking about the given pairs.
func checksBody(t *testing.T, checks ...apigen.PermissionCheck) string {
	t.Helper()
	raw, err := json.Marshal(apigen.PermissionCheckRequest{Checks: checks})
	require.NoError(t, err)
	return string(raw)
}

// TestCheckPermissions_AnswersEachPairInOrder asks two actions the
// engine decides differently and reads both answers back in the order
// asked, each carrying the pair it answers.
func TestCheckPermissions_AnswersEachPairInOrder(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{grn.New("root", user.ServiceType, "owner-sub"), org.ActionOperatorRead})

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: org.ActionOperatorRegister},
		apigen.PermissionCheck{Action: org.ActionOperatorRead},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []apigen.PermissionCheckResult{
		{Action: org.ActionOperatorRegister, Decision: apigen.DecisionDeny},
		{Action: org.ActionOperatorRead, Decision: apigen.DecisionAllow},
	}, decodeBody[apigen.PermissionCheckAnswer](t, rec).Results)
}

// TestCheckPermissions_DeniesAnActionGaramDoesNotDefine holds that a
// name no operation checks is answered false even where the engine
// would allow it, as a role's `iam:org.*` would. The engine here allows
// both names; the defined one is the control, answered true, so what
// denies the other is the vocabulary rather than the engine.
func TestCheckPermissions_DeniesAnActionGaramDoesNotDefine(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	subject := grn.New("root", user.ServiceType, "owner-sub")
	f.permit(permission{subject, "iam:org.frobnicate"}, permission{subject, org.ActionOrgEdit})

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: "iam:org.frobnicate"},
		apigen.PermissionCheck{Action: org.ActionOrgEdit},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	results := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
	require.Len(t, results, 2)
	assert.Equal(t, apigen.DecisionDeny, results[0].Decision, "an undefined action is denied")
	assert.Equal(t, apigen.DecisionAllow, results[1].Decision, "a defined action the engine allows is allowed")
}

// TestCheckPermissions_AsksAboutTheNamedResource holds that a resource
// is checked as the GRN its own operation checks: the engine here
// allows one group and not another, and the same action on each is
// answered apart.
func TestCheckPermissions_AsksAboutTheNamedResource(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	allowedGroup := grn.New(slug, org.ServiceTypeGroup, "eng")
	f.answers(func(q policydecision.Question) (bool, error) {
		return q.Resource == allowedGroup, nil
	})

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: org.ActionGroupUpdate,
			Resource: &apigen.PermissionResource{Type: apigen.PermissionResourceTypeGroup, Id: "eng"}},
		apigen.PermissionCheck{Action: org.ActionGroupUpdate,
			Resource: &apigen.PermissionResource{Type: apigen.PermissionResourceTypeGroup, Id: "ops"}},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	results := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
	require.Len(t, results, 2)
	assert.Equal(t, apigen.DecisionAllow, results[0].Decision)
	assert.Equal(t, "eng", results[0].Resource.Id, "an answer carries the resource it answers")
	assert.Equal(t, apigen.DecisionDeny, results[1].Decision)
}

// TestCheckPermissions_AsksPermitWriteWithoutThePermits holds that
// iam:permit.write is asked as a write of a permit decides it, which
// leaves the organization's permits out (ADR-0175), and that no other
// action is: the service here allows a question only where it is asked
// without the permits, so the allow is the flag's, and the group
// update asked beside it is the control, asked with them and denied.
func TestCheckPermissions_AsksPermitWriteWithoutThePermits(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	var asked []policydecision.Question
	f.answers(func(q policydecision.Question) (bool, error) {
		asked = append(asked, q)
		return q.WithoutPermits, nil
	})

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: org.ActionPermitWrite},
		apigen.PermissionCheck{Action: org.ActionGroupCreate},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []apigen.PermissionCheckResult{
		{Action: org.ActionPermitWrite, Decision: apigen.DecisionAllow},
		{Action: org.ActionGroupCreate, Decision: apigen.DecisionDeny},
	}, decodeBody[apigen.PermissionCheckAnswer](t, rec).Results)
	var without []string
	for _, q := range asked {
		if q.WithoutPermits {
			without = append(without, q.Action)
		}
	}
	assert.Equal(t, []string{org.ActionPermitWrite}, without, "only a permit write leaves the permits out")
}

// TestCheckPermissions_BoundsTheRequest accepts fifty pairs and
// refuses fifty-one and none. Fifty is the control: the same pairs,
// one fewer, are answered, so the refusal is the bound's.
func TestCheckPermissions_BoundsTheRequest(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit()
	pairs := func(n int) []apigen.PermissionCheck {
		out := make([]apigen.PermissionCheck, n)
		for i := range out {
			out[i] = apigen.PermissionCheck{Action: org.ActionOrgRead}
		}
		return out
	}
	path := "/orgs/" + slug + "/permission-checks"

	rec := f.do(t, "POST", path, checksBody(t, pairs(50)...), owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.PermissionCheckAnswer](t, rec).Results, 50)

	rec = f.do(t, "POST", path, checksBody(t, pairs(51)...), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = f.do(t, "POST", path, `{"checks":[]}`, owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// TestCheckPermissions_RefusesAMalformedResource refuses a resource
// type the operation does not name and an identifier no GRN can hold.
// The well-formed pair is the control.
func TestCheckPermissions_RefusesAMalformedResource(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit()
	path := "/orgs/" + slug + "/permission-checks"

	rec := f.do(t, "POST", path, `{"checks":[{"action":"iam:group.read","resource":{"type":"group","id":"eng"}}]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	for _, body := range []string{
		`{"checks":[{"action":"iam:group.read","resource":{"type":"team","id":"eng"}}]}`,
		`{"checks":[{"action":"iam:group.read","resource":{"type":"group","id":"*"}}]}`,
	} {
		rec = f.do(t, "POST", path, body, owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
	}
}

// TestCheckPermissions_RefusesANonMember holds that membership is the
// precondition here as on every operation inside an org. The member
// asking the same question is the control.
func TestCheckPermissions_RefusesANonMember(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	outsider := f.sessionCookieFor(t, "outsider-sub", "Outsider")
	slug := createOrg(t, f, owner, "acme")
	f.permit()
	body := checksBody(t, apigen.PermissionCheck{Action: org.ActionOrgRead})
	path := "/orgs/" + slug + "/permission-checks"

	assert.Equal(t, http.StatusOK, f.do(t, "POST", path, body, owner).Code)
	rec := f.do(t, "POST", path, body, outsider)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.False(t, strings.Contains(rec.Body.String(), "results"))
}

// TestCheckPermissions_AnswersUnknownWhereCheckIsNotTheDecision holds
// that an action a delegation grant also decides is answered unknown
// where everything this operation reads allows it: the mint's check
// allows here, and the grant is not read. The engine here allows
// everything, and the plainly checked action is the control.
func TestCheckPermissions_AnswersUnknownWhereCheckIsNotTheDecision(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	f.authority.EXPECT().AuthorizeOperation(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: org.ActionBotCreate},
		apigen.PermissionCheck{Action: org.ActionOperatorRegister},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	results := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
	require.Len(t, results, 2)
	assert.Equal(t, apigen.DecisionUnknown, results[0].Decision, "a delegation grant decides iam:bot.create")
	assert.Equal(t, apigen.DecisionAllow, results[1].Decision, "Check alone decides iam:operator.register")
}

// TestCheckPermissions_AsksAGrantActionAsItsMintDoes holds that every
// action a delegation grant decides is put to the check its mint runs,
// with the mint's actor, organization, operation and object: the
// organization, or the bot the operation acts on. That check denying
// answers deny, and allowing answers unknown, since the grant is left.
func TestCheckPermissions_AsksAGrantActionAsItsMintDoes(t *testing.T) {
	botX := &apigen.PermissionResource{Type: apigen.PermissionResourceTypeBot, Id: "x"}
	tests := []struct {
		action   string
		resource *apigen.PermissionResource
		onBot    bool
	}{
		{org.ActionBotCreate, nil, false},
		{org.ActionBotTemplatePublish, nil, false},
		{org.ActionExecutionProfileRead, nil, false},
		{org.ActionBotConfigure, botX, true},
		{org.ActionBotRecover, botX, true},
		{org.ActionBotExecutionRead, botX, true},
	}
	for _, tc := range tests {
		t.Run(tc.action, func(t *testing.T) {
			f := newFixture(t)
			owner := f.sessionCookieFor(t, "owner-sub", "Owner")
			slug := createOrg(t, f, owner, "acme")
			object := orgGRNOf(slug)
			if tc.onBot {
				object = grn.New(slug, bot.ServiceType, "x")
			}
			denied := errorx.New(errorx.KindPermissionDenied, "insufficient role")
			f.authority.EXPECT().AuthorizeOperation(mock.Anything, userGRNOf("owner-sub"), orgGRNOf(slug), object,
				operator.Operation(tc.action)).Return(denied).Once()
			f.authority.EXPECT().AuthorizeOperation(mock.Anything, userGRNOf("owner-sub"), orgGRNOf(slug), object,
				operator.Operation(tc.action)).Return(nil).Once()
			ask := func() apigen.PermissionDecision {
				rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks",
					checksBody(t, apigen.PermissionCheck{Action: tc.action, Resource: tc.resource}), owner)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				return decodeBody[apigen.PermissionCheckAnswer](t, rec).Results[0].Decision
			}

			assert.Equal(t, apigen.DecisionDeny, ask(), "the mint's check denies")
			assert.Equal(t, apigen.DecisionUnknown, ask(), "the mint's check allows, and the grant is left")
		})
	}
}

// TestCheckPermissions_AsksDelegationAsItsWritesDo holds that
// iam:operator.delegate is put to the check every write of a delegation
// runs, with the caller and the organization, and answered by it: a
// deny answers deny, an allow answers allow, and a check that cannot
// decide fails the request. Each answer is the control for the others.
func TestCheckPermissions_AsksDelegationAsItsWritesDo(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	asked := func(err error) {
		f.authority.EXPECT().AuthorizeDelegation(mock.Anything, userGRNOf("owner-sub"), orgGRNOf(slug)).
			Return(err).Once()
	}
	asked(errorx.New(errorx.KindPermissionDenied, "insufficient role"))
	asked(nil)
	asked(errorx.New(errorx.KindUnavailable, "current authorization"))
	ask := func() *httptest.ResponseRecorder {
		return f.do(t, "POST", "/orgs/"+slug+"/permission-checks",
			checksBody(t, apigen.PermissionCheck{Action: org.ActionOperatorDelegate}), owner)
	}
	decision := func(rec *httptest.ResponseRecorder) apigen.PermissionDecision {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.PermissionCheckAnswer](t, rec).Results[0].Decision
	}

	assert.Equal(t, apigen.DecisionDeny, decision(ask()), "the writes' check denies")
	assert.Equal(t, apigen.DecisionAllow, decision(ask()), "the writes' check allows, and nothing else decides them")
	rec := ask()
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "results", "no pair is answered")
}

// TestCheckPermissions_FailsWholeWhenAMintCheckCannotDecide holds that
// a mint's check that fails to decide fails the request, as an engine
// error does, rather than reading as a deny. The same request answered
// is the control.
func TestCheckPermissions_FailsWholeWhenAMintCheckCannotDecide(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.authority.EXPECT().AuthorizeOperation(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errorx.New(errorx.KindUnavailable, "current authorization")).Once()
	f.authority.EXPECT().AuthorizeOperation(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Once()
	body := checksBody(t, apigen.PermissionCheck{Action: org.ActionBotTemplatePublish})
	path := "/orgs/" + slug + "/permission-checks"

	rec := f.do(t, "POST", path, body, owner)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "results", "no pair is answered")

	rec = f.do(t, "POST", path, body, owner)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

// TestCheckPermissions_AsksWhatCheckDecidesInOneBatch holds that the
// pairs Check alone decides reach the service together, each the
// question it would be alone, and that the answers stay with their
// pairs. The member asks what an owner's permit, a block and an action
// nobody holds each answer.
func TestCheckPermissions_AsksWhatCheckDecidesInOneBatch(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	var asked []policydecision.Question
	f.answers(func(q policydecision.Question) (bool, error) {
		asked = append(asked, q)
		return q.Action != org.ActionOrgDelete, nil
	})
	before := f.batches.Load()

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		apigen.PermissionCheck{Action: org.ActionOrgDelete},
		apigen.PermissionCheck{Action: "iam:org.frobnicate"},
		apigen.PermissionCheck{Action: org.ActionPermitWrite},
		apigen.PermissionCheck{Action: org.ActionGroupUpdate,
			Resource: &apigen.PermissionResource{Type: apigen.PermissionResourceTypeGroup, Id: "eng"}},
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var decisions []apigen.PermissionDecision
	for _, r := range decodeBody[apigen.PermissionCheckAnswer](t, rec).Results {
		decisions = append(decisions, r.Decision)
	}
	assert.Equal(t, []apigen.PermissionDecision{
		apigen.DecisionDeny, apigen.DecisionDeny, apigen.DecisionAllow, apigen.DecisionAllow,
	}, decisions)
	assert.Equal(t, int64(1), int64(f.batches.Load()-before), "one batch")
	subject := userGRNOf("owner-sub")
	assert.Equal(t, []policydecision.Question{
		{Subject: subject, Action: org.ActionOrgDelete, Resource: orgGRNOf(slug), Probe: true, WithoutPermits: true},
		{Subject: subject, Action: org.ActionPermitWrite, Resource: orgGRNOf(slug), Probe: true, WithoutPermits: true},
		{Subject: subject, Action: org.ActionGroupUpdate, Resource: grn.New(slug, org.ServiceTypeGroup, "eng"), Probe: true},
	}, asked)
}

// TestCheckPermissions_AsksBotConfigureOnTheOrganizationByCheck holds
// that iam:bot.configure on the organization, which applying a skill to
// it enforces by Check alone, is answered as Check decides it, with no
// grant read, and does not fail the pairs beside it.
func TestCheckPermissions_AsksBotConfigureOnTheOrganizationByCheck(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	allowed := true
	f.answers(func(q policydecision.Question) (bool, error) {
		return allowed || q.Action == org.ActionOrgRead, nil
	})
	ask := func() []apigen.PermissionCheckResult {
		rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
			apigen.PermissionCheck{Action: org.ActionBotConfigure},
			apigen.PermissionCheck{Action: org.ActionOrgRead},
		), owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
	}

	assert.Equal(t, apigen.DecisionAllow, ask()[0].Decision)
	allowed = false
	got := ask()
	assert.Equal(t, apigen.DecisionDeny, got[0].Decision)
	assert.Equal(t, apigen.DecisionAllow, got[1].Decision)
}

// TestCheckPermissions_FailsWholeOnAnEntryNotDecided holds that a
// batch entry the service refused is never answered as a denial: a
// bot that is not its subject's is refused as a question alone is, and
// any other refusal is unavailable. A denial beside a policy that
// failed to evaluate is still a denial.
func TestCheckPermissions_FailsWholeOnAnEntryNotDecided(t *testing.T) {
	refusal := policydecision.Reasons{{Error: "refused"}: {}}
	for name, tc := range map[string]struct {
		entry  policydecision.Decision
		status int
	}{
		"refused actor":    {policydecision.Decision{ActorRefused: true, Reasons: refusal}, http.StatusForbidden},
		"refused question": {policydecision.Decision{Reasons: refusal}, http.StatusServiceUnavailable},
		"failed policy": {policydecision.Decision{
			Reasons: policydecision.Reasons{{PolicyID: "p", Error: "overflow"}: {}},
		}, http.StatusOK},
		"no applicable principal": {policydecision.Decision{Reasons: policydecision.Reasons{}}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			owner := f.sessionCookieFor(t, "owner-sub", "Owner")
			slug := createOrg(t, f, owner, "acme")
			f.decisions.EXPECT().Evaluations(mock.Anything, mock.Anything).
				Return([]policydecision.Decision{{Allowed: true}, tc.entry}, nil)

			rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
				apigen.PermissionCheck{Action: org.ActionOrgRead},
				apigen.PermissionCheck{Action: org.ActionOrgDelete},
			), owner)

			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.status == http.StatusOK {
				got := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
				assert.Equal(t, apigen.DecisionDeny, got[1].Decision)
			}
		})
	}
}

// TestCheckPermissions_RefusesAPairNoOperationChecks refuses an action
// paired with a kind none of its operations address, naming the pair.
// The same actions on the kinds they are checked on are the control.
func TestCheckPermissions_RefusesAPairNoOperationChecks(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit()
	path := "/orgs/" + slug + "/permission-checks"
	eng := &apigen.PermissionResource{Type: apigen.PermissionResourceTypeGroup, Id: "eng"}

	rec := f.do(t, "POST", path, checksBody(t,
		apigen.PermissionCheck{Action: org.ActionOperatorRegister},
		apigen.PermissionCheck{Action: org.ActionGroupUpdate, Resource: eng},
	), owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = f.do(t, "POST", path, checksBody(t, apigen.PermissionCheck{Action: org.ActionOperatorRegister, Resource: eng}), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "iam:operator.register is not checked on a resource of type group")

	rec = f.do(t, "POST", path, checksBody(t, apigen.PermissionCheck{Action: org.ActionGroupUpdate}), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "iam:group.update is not checked on the organization")
}

// TestCheckPermissions_EveryActionPairsWithSomething asks every action
// garam defines on the organization and on each resource kind, and
// holds that at least one of those pairs is answered. An action left
// out of the pairing rules is refused on all of them.
func TestCheckPermissions_EveryActionPairsWithSomething(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit()
	path := "/orgs/" + slug + "/permission-checks"
	resources := []*apigen.PermissionResource{nil}
	for _, kind := range []apigen.PermissionResourceType{
		apigen.PermissionResourceTypeGroup, apigen.PermissionResourceTypeProject,
		apigen.PermissionResourceTypeBot, apigen.PermissionResourceTypePolicy,
		apigen.PermissionResourceTypeInstallation, apigen.PermissionResourceTypeInstance,
	} {
		resources = append(resources, &apigen.PermissionResource{Type: kind, Id: "x"})
	}
	f.authority.EXPECT().AuthorizeOperation(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	f.authority.EXPECT().AuthorizeDelegation(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	actions := org.Actions()
	require.NotEmpty(t, actions)

	for _, action := range actions {
		answered := 0
		for _, resource := range resources {
			rec := f.do(t, "POST", path, checksBody(t, apigen.PermissionCheck{Action: action, Resource: resource}), owner)
			if rec.Code == http.StatusOK {
				answered++
			}
		}
		assert.Positive(t, answered, "%s pairs with nothing", action)
	}
}

// TestCheckPermissions_FailsWholeWhenTheEngineCannotDecide holds that
// an engine error on one pair fails the request rather than answering
// the pairs around it. The same request with an engine that answers is
// the control.
func TestCheckPermissions_FailsWholeWhenTheEngineCannotDecide(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	failing := true
	f.answers(func(q policydecision.Question) (bool, error) {
		if failing && q.Action == org.ActionPluginManage {
			return false, errorx.New(errorx.KindUnavailable, "engine unreachable")
		}
		return true, nil
	})
	body := checksBody(t,
		apigen.PermissionCheck{Action: org.ActionOrgRead},
		apigen.PermissionCheck{Action: org.ActionOrgUpdate},
		apigen.PermissionCheck{Action: org.ActionOrgDelete},
	)
	path := "/orgs/" + slug + "/permission-checks"

	rec := f.do(t, "POST", path, body, owner)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "results", "no pair is answered")

	failing = false
	rec = f.do(t, "POST", path, body, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.PermissionCheckAnswer](t, rec).Results, 3)
}

// TestCheckPermissions_AMissingResourceAnswersAsADeniedOne holds that
// a group or project that does not exist is answered as one that
// exists and is denied, so the answer tells no one what exists. The
// existing resource beside it is the control for each kind.
func TestCheckPermissions_AMissingResourceAnswersAsADeniedOne(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	orgG := orgGRNOf(slug)
	require.NoError(t, f.orgs.CreateGroup(testCtx(t),
		org.NewGroup(grn.New(slug, org.ServiceTypeGroup, "eng"), "Engineering", orgG)))
	require.NoError(t, f.orgs.CreateProject(testCtx(t),
		org.NewProject(grn.New(slug, org.ServiceTypeProject, "web"), "Web", orgG)))
	f.permit()
	pair := func(action string, kind apigen.PermissionResourceType, id string) apigen.PermissionCheck {
		return apigen.PermissionCheck{Action: action, Resource: &apigen.PermissionResource{Type: kind, Id: id}}
	}

	rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks", checksBody(t,
		pair(org.ActionGroupUpdate, apigen.PermissionResourceTypeGroup, "eng"),
		pair(org.ActionGroupUpdate, apigen.PermissionResourceTypeGroup, "ghost"),
		pair(org.ActionProjectUpdate, apigen.PermissionResourceTypeProject, "web"),
		pair(org.ActionProjectUpdate, apigen.PermissionResourceTypeProject, "ghost"),
	), owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	results := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results
	require.Len(t, results, 4)
	for _, r := range results {
		assert.Equal(t, apigen.DecisionDeny, r.Decision, "%s on %s", r.Action, r.Resource.Id)
	}
}

// TestCheckPermissions_DecidesOperatorReadByCheck pins
// iam:operator.read as an action Check decides, though a console may
// also hand a hosted operator an authority for it (#1374): garam's own
// operator reads are enforced by Check alone, as
// iam:bot-template.read's are, and a mint the grant does not cover is
// refused at the mint. The engine allowing the read and then refusing
// it are both answered as decided.
func TestCheckPermissions_DecidesOperatorReadByCheck(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	allowed := true
	f.answers(func(policydecision.Question) (bool, error) { return allowed, nil })
	ask := func() apigen.PermissionDecision {
		rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks",
			checksBody(t, apigen.PermissionCheck{Action: org.ActionOperatorRead}), owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.PermissionCheckAnswer](t, rec).Results[0].Decision
	}

	assert.Equal(t, apigen.DecisionAllow, ask())
	allowed = false
	assert.Equal(t, apigen.DecisionDeny, ask())
}
