package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// seedBot puts a bot of the org in the store. It is seeded rather
// than posted because an operator provisions a bot from outside
// garam (ADR-0012) and this listener creates none.
func seedBot(t *testing.T, f *fixture, orgSlug string) grn.GRN {
	t.Helper()
	g, err := bot.NewGRN(orgGRNOf(orgSlug))
	require.NoError(t, err)
	a, err := bot.New(g, orgGRNOf(orgSlug))
	require.NoError(t, err)
	require.NoError(t, f.bots.Create(testCtx(t), a))
	return g
}

func orgGRNOf(slug string) grn.GRN {
	return grn.Org(slug)
}

func userGRNOf(subject string) grn.GRN {
	return grn.New("root", user.ServiceType, subject)
}

func TestBotRead_MemberReadsWhereOthersAreRefused(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	otherOwner := f.sessionCookieFor(t, "other-owner-sub", "Other Owner")
	otherSlug := createOrg(t, f, otherOwner, "globex")

	// The outsider is permitted the action and belongs to another org;
	// the stranger belongs to this one and is permitted nothing. Each
	// isolates one half of the check, and the member is the case that
	// stops being answered when either half is removed.
	f.permit(
		permission{userGRNOf("member-sub"), org.ActionBotRead},
		permission{userGRNOf("outsider-sub"), org.ActionBotRead},
	)
	member := f.sessionCookieFor(t, "member-sub", "Member")
	outsider := f.sessionCookieFor(t, "outsider-sub", "Outsider")
	stranger := f.sessionCookieFor(t, "stranger-sub", "Stranger")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("member-sub"), org.RoleMember)))
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("stranger-sub"), org.RoleMember)))
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(otherSlug), userGRNOf("outsider-sub"), org.RoleMember)))

	held := seedBot(t, f, slug)
	operator := grn.New(slug, bot.ServiceTypeOperator, "field-one")
	_, err := f.bots.Assign(testCtx(t), held, operator)
	require.NoError(t, err)
	reassigned, err := f.bots.Assign(testCtx(t), held, operator)
	require.NoError(t, err)
	require.Equal(t, 2, reassigned.Epoch)

	rec := f.do(t, "GET", "/orgs/"+slug+"/bots", "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	listed := decodeBody[apigen.BotPage](t, rec).Bots
	require.Len(t, listed, 1)
	assert.Equal(t, held.String(), listed[0].Grn)
	require.NotNil(t, listed[0].Assignment)
	assert.Equal(t, 2, listed[0].Assignment.Epoch)

	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeBody[apigen.Bot](t, rec)
	assert.Equal(t, held.String(), got.Grn)
	assert.Equal(t, orgGRNOf(slug).String(), got.OrgGrn)
	// What the operator reports and what the bot reports are separate
	// fields carrying separate values (ADR-0012).
	assert.Equal(t, apigen.BotProvisioningStatePending, got.ProvisioningState)
	assert.Equal(t, apigen.BotRuntimeStateUnknown, got.RuntimeState)
	require.NotNil(t, got.Assignment)
	assert.Equal(t, operator.String(), got.Assignment.AssigneeGrn)
	assert.NotContains(t, rec.Body.String(), "operatorGrn",
		"the assignee is named once, by assigneeGrn, and by no legacy field (ADR-0117)")
	assert.Equal(t, 2, got.Assignment.Epoch, "the current epoch, not the one it replaced")

	// A member of another org is refused the action it is permitted.
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots", "", outsider)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", outsider)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Their own org answers, and it holds no bot of this one.
	rec = f.do(t, "GET", "/orgs/"+otherSlug+"/bots", "", outsider)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.BotPage](t, rec).Bots)

	// A member of this org the evaluator denies is refused too, so
	// membership alone does not admit.
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots", "", stranger)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", stranger)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

// TestBotRead_TheFormerAgentRoutesAreNotFound holds ADR-0330 for the
// browser API: a member the bot routes answer is answered 404 on each
// route the resource had before the rename, so no alias serves it.
func TestBotRead_TheFormerAgentRoutesAreNotFound(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("member-sub"), org.ActionBotRead})
	member := f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("member-sub"), org.RoleMember)))
	held := seedBot(t, f, slug)

	rec := f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, path := range []string{
		"/orgs/" + slug + "/agents",
		"/orgs/" + slug + "/agents/" + held.Identifier,
		"/orgs/" + slug + "/agent-enrollments",
		"/orgs/" + slug + "/agent-supervisors",
	} {
		rec = f.do(t, "GET", path, "", member)
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
	}
}

func TestBotRead_SignedOutIsRefused(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("member-sub"), org.ActionBotRead})
	member := f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("member-sub"), org.RoleMember)))
	held := seedBot(t, f, slug)

	rec := f.do(t, "GET", "/orgs/"+slug+"/bots", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// The same two requests carrying a session are answered, so the
	// refusal is the missing session and not the paths.
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots", "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[apigen.BotPage](t, rec).Bots, 1)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", member)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestBotRead_AssignmentIsAbsentWhileNoOperatorHolds(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	otherOwner := f.sessionCookieFor(t, "other-owner-sub", "Other Owner")
	otherSlug := createOrg(t, f, otherOwner, "globex")
	f.permit(permission{userGRNOf("member-sub"), org.ActionBotRead})
	member := f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf("member-sub"), org.RoleMember)))

	held := seedBot(t, f, slug)
	_, err := f.bots.Assign(testCtx(t), held, grn.New(slug, bot.ServiceTypeOperator, "field-one"))
	require.NoError(t, err)
	loose := seedBot(t, f, slug)
	elsewhere := seedBot(t, f, otherSlug)

	// The assigned bot carries the field and the unassigned one does
	// not, so its absence is the missing operator and not the endpoint.
	rec := f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotNil(t, decodeBody[apigen.Bot](t, rec).Assignment)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+loose.Identifier, "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, decodeBody[apigen.Bot](t, rec).Assignment)

	rec = f.do(t, "GET", "/orgs/"+slug+"/bots", "", member)
	require.Equal(t, http.StatusOK, rec.Code)
	listed := decodeBody[apigen.BotPage](t, rec).Bots
	require.Len(t, listed, 2, "the org's own bots and no other org's")
	assigned := map[string]bool{}
	for _, a := range listed {
		assigned[a.Grn] = a.Assignment != nil
	}
	// Both GRNs have to be in the listing before their assignment is
	// read: a missing key reports false exactly as a listed bot that
	// carries no operator does.
	require.Contains(t, assigned, held.String())
	require.Contains(t, assigned, loose.String())
	assert.True(t, assigned[held.String()])
	assert.False(t, assigned[loose.String()])

	// An identifier this org does not own is not found, whether it names
	// nothing or another org's bot.
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/deadbeefdeadbeef", "", member)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+elsewhere.Identifier, "", member)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// registerOperator puts a registered operator of the org in the store
// and returns its GRN.
func registerOperator(t *testing.T, f *fixture, orgSlug, id string) grn.GRN {
	t.Helper()
	o, err := operator.New(orgGRNOf(orgSlug), id, userGRNOf("owner-sub"), operator.DetailsPatch{})
	require.NoError(t, err)
	_, err = f.operators.Register(testCtx(t), o)
	require.NoError(t, err)
	return o.GRN
}

// operatorGRNOf names an operator of the org.
func operatorGRNOf(orgSlug, id string) grn.GRN {
	return grn.New(orgSlug, bot.ServiceTypeOperator, id)
}

func TestBotStatus_CarriesWhenEachStateBeganAndItsEvents(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	otherOwner := f.sessionCookieFor(t, "other-owner-sub", "Other Owner")
	otherSlug := createOrg(t, f, otherOwner, "globex")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead}, permission{userGRNOf("other-owner-sub"), org.ActionBotRead})

	g := seedBot(t, f, slug)
	a, err := f.bots.Get(testCtx(t), g)
	require.NoError(t, err)
	setupDone := a.CreatedAt.Add(-3 * time.Minute).Truncate(time.Second)
	a.ProvisioningSince = setupDone
	a.RuntimeSince = setupDone.Add(time.Minute)
	f.bots.events = map[string][]bot.Event{g.String(): {
		{At: setupDone.Add(time.Minute), Kind: bot.EventRuntime, State: "connected", Previous: "unknown"},
		{At: setupDone, Kind: bot.EventProvisioning, State: "ready", Previous: "provisioned"},
	}}

	rec := f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeBody[apigen.Bot](t, rec)
	assert.True(t, got.ProvisioningSince.Equal(setupDone))
	assert.True(t, got.RuntimeSince.Equal(setupDone.Add(time.Minute)))

	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier+"/events", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	events := decodeBody[apigen.BotEventPage](t, rec).Events
	require.Len(t, events, 2)
	assert.Equal(t, apigen.BotEventKind("runtime"), events[0].Kind)
	assert.Equal(t, "connected", events[0].State)
	assert.Equal(t, "unknown", events[0].Previous)

	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier+"/events?pageSize=1", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	page := decodeBody[apigen.BotEventPage](t, rec)
	assert.Len(t, page.Events, 1)
	assert.NotNil(t, page.NextPageToken, "the second event is on the next page")

	// A bot with no change of state answers an empty list, not null.
	quiet := seedBot(t, f, slug)
	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/"+quiet.Identifier+"/events", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"events":[]}`, rec.Body.String())

	// Refusals: signed out, no permission, another org's bot, a bad limit.
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier+"/events", "").Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier+"/events", "", f.sessionCookieFor(t, "stranger-sub", "Stranger")).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/orgs/"+otherSlug+"/bots/"+g.Identifier+"/events", "", otherOwner).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", "/orgs/"+slug+"/bots/"+g.Identifier+"/events?pageSize=-1", "", owner).Code)
}
