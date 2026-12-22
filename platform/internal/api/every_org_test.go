package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// everyOrgFixture is a member of three organizations, each with its own
// conversations.
type everyOrgFixture struct {
	*chatFixture
	acme, beta, gamma grn.GRN
}

func newEveryOrgFixture(t *testing.T) *everyOrgFixture {
	t.Helper()
	f := newChatFixture(t)
	// The group nobody wrote in would be one conversation more.
	f.store.groups = nil
	out := &everyOrgFixture{chatFixture: f, acme: orgGRNOf(f.slug)}
	for name, into := range map[string]*grn.GRN{"beta": &out.beta, "gamma": &out.gamma} {
		*into = orgGRNOf(createOrg(t, f.fixture, f.admin, name))
		require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(*into, userGRNOf("member-sub"), org.RoleMember)))
	}
	return out
}

// hears keeps a message from the named bot of o to the member.
func (f *everyOrgFixture) hears(t *testing.T, o grn.GRN, bot, body string) {
	t.Helper()
	_, err := f.store.Post(testCtx(t), o, "grn:"+o.Identifier+"/iam/bot/"+bot, false,
		chat.Draft{To: userGRNOf("member-sub").String(), Body: body})
	require.NoError(t, err)
}

func (f *everyOrgFixture) chats(t *testing.T, query string) apigen.MyChatList {
	t.Helper()
	rec := f.do(t, "GET", "/me/chats"+query, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.MyChatList](t, rec)
}

func bodies(l apigen.MyChatList) []string {
	out := []string{}
	for _, c := range l.Conversations {
		out = append(out, c.Last.Body)
	}
	return out
}

func states(l apigen.MyChatList) map[string]apigen.OrgReadState {
	out := map[string]apigen.OrgReadState{}
	for _, o := range *l.Orgs {
		out[o.Name] = o.State
	}
	return out
}

func (f *everyOrgFixture) hearsAll(t *testing.T) {
	t.Helper()
	f.hears(t, f.acme, "ops", "from acme")
	f.hears(t, f.beta, "ops", "from beta")
	f.hears(t, f.gamma, "ops", "from gamma")
}

func TestListMyChats_AnOrganizationThatDoesNotAnswerKeepsNoneOfTheOthersBack(t *testing.T) {
	down := errors.New("its key does not open")
	for name, c := range map[string]struct {
		breaks func(f *everyOrgFixture)
		want   apigen.OrgReadState
	}{
		"its store fails":    {func(f *everyOrgFixture) { f.store.fail = map[grn.GRN]error{f.beta: down} }, apigen.OrgReadUnavailable},
		"its questions fail": {func(f *everyOrgFixture) { f.faultOn = map[grn.GRN]error{f.beta: down} }, apigen.OrgReadUnavailable},
		"it takes longer than its time": {func(f *everyOrgFixture) {
			f.store.stall = map[grn.GRN]bool{f.beta: true}
			f.server.SetOrgReadWithin(50 * time.Millisecond)
		}, apigen.OrgReadSlow},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEveryOrgFixture(t)
			f.hearsAll(t)
			c.breaks(f)

			got := f.chats(t, "")
			assert.Equal(t, []string{"from gamma", "from acme"}, bodies(got))
			assert.Equal(t, 2, got.Unread)
			assert.Equal(t, map[string]apigen.OrgReadState{"acme": apigen.OrgReadDone, "beta": c.want, "gamma": apigen.OrgReadDone}, states(got))
		})
	}
}

func TestListMyChats_FailsWhereNoOrganizationWasRead(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.hearsAll(t)
	down := errors.New("down")
	f.store.fail = map[grn.GRN]error{f.acme: down, f.beta: down, f.gamma: down}

	rec := f.do(t, "GET", "/me/chats", "", f.member)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
}

// TestListMyChats_PagesLoseAndRepeatNothingAcrossAFailure holds that
// the token keeps each organization's own place, so one that fails
// between two pages goes on from where it was once it answers again.
func TestListMyChats_PagesLoseAndRepeatNothingAcrossAFailure(t *testing.T) {
	f := newEveryOrgFixture(t)
	for _, o := range []grn.GRN{f.acme, f.beta} {
		f.hears(t, o, "ops", o.Identifier+" ops")
		f.hears(t, o, "qa", o.Identifier+" qa")
		f.hears(t, o, "ops", o.Identifier+" ops again")
	}

	first := f.chats(t, "?pageSize=1")
	require.Equal(t, []string{f.beta.Identifier + " ops again"}, bodies(first))
	require.NotNil(t, first.NextPageToken)

	f.store.fail = map[grn.GRN]error{f.beta: errors.New("down")}
	without := f.chats(t, "?pageSize=1&pageToken="+*first.NextPageToken)
	require.Equal(t, []string{f.acme.Identifier + " ops again"}, bodies(without))
	require.NotNil(t, without.NextPageToken)

	f.store.fail = nil
	rest := f.chats(t, "?pageSize=5&pageToken="+*without.NextPageToken)
	assert.Equal(t, []string{f.beta.Identifier + " qa", f.acme.Identifier + " qa"}, bodies(rest))
	assert.Nil(t, rest.NextPageToken)
}

func TestListMyChats_ReadsOneOrganizationAloneAndOnlyTheCallersOwn(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.hearsAll(t)

	one := f.chats(t, "?org="+f.beta.Identifier)
	assert.Equal(t, []string{"from beta"}, bodies(one))
	assert.Equal(t, map[string]apigen.OrgReadState{"beta": apigen.OrgReadDone}, states(one))

	other := createOrg(t, f.fixture, f.admin, "delta")
	of := f.do(t, "GET", "/me/chats?org="+other, "", f.member)
	none := f.do(t, "GET", "/me/chats?org=nothing-there", "", f.member)
	assert.Equal(t, http.StatusNotFound, of.Code, of.Body.String())
	assert.Equal(t, none.Code, of.Code)
	assert.JSONEq(t, none.Body.String(), of.Body.String())

	_, err := f.orgs.SuspendMember(testCtx(t), f.beta, userGRNOf("member-sub"), "")
	require.NoError(t, err)
	left := f.chats(t, "")
	assert.Equal(t, []string{"from gamma", "from acme"}, bodies(left))
	assert.NotContains(t, states(left), "beta")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/me/chats?org="+f.beta.Identifier, "", f.member).Code)
}

// TestListMyChats_NamesThreeTeamsOfThoseTheCallerMayRead holds that a
// team the caller may not read is neither named nor counted.
func TestListMyChats_NamesThreeTeamsOfThoseTheCallerMayRead(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.hears(t, f.acme, "ops", "hello")
	var teams []chat.Team
	readable := map[grn.GRN]bool{}
	for _, name := range []string{"a", "b", "c", "d", "hidden"} {
		g, err := grn.Parse("grn:" + f.slug + "/iam/group/" + name)
		require.NoError(t, err)
		teams = append(teams, chat.Team{GRN: g.String(), Name: name})
		readable[g] = name != "hidden"
	}
	bot := "grn:" + f.slug + "/iam/bot/ops"
	f.store.parties = map[grn.GRN]map[string]chat.Party{f.acme: {bot: {Name: "Ops", Teams: teams}}}
	f.grants = func(q policydecision.Question) bool { return q.Action == org.ActionGroupRead && readable[q.Resource] }

	got := f.chats(t, "").Conversations
	require.Len(t, got, 1)
	assert.Equal(t, "Ops", *got[0].WithName)
	var named []string
	for _, team := range got[0].Teams {
		named = append(named, team.Name)
	}
	assert.Equal(t, []string{"a", "b", "c"}, named)
	assert.Equal(t, 1, got[0].MoreTeams)
}

// TestListMyChats_APanicWhileOneIsReadKeepsNoneOfTheOthersBack holds
// the recovery of the goroutine each organization is read in, which the
// one around the handler does not reach.
func TestListMyChats_APanicWhileOneIsReadKeepsNoneOfTheOthersBack(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.hearsAll(t)
	f.store.reading = func(o grn.GRN) {
		if o == f.beta {
			panic("a defect")
		}
	}

	got := f.chats(t, "")
	assert.Equal(t, []string{"from gamma", "from acme"}, bodies(got))
	assert.Equal(t, apigen.OrgReadUnavailable, states(got)["beta"])
}

// TestListMyChats_ReadsNoMoreAtOnceThanTheProcessHasTurnsFor holds the
// limit that leaves the database pool a connection: requests side by
// side share it, and each still reads every organization.
func TestListMyChats_ReadsNoMoreAtOnceThanTheProcessHasTurnsFor(t *testing.T) {
	const turns, requests = 3, 6
	f := newEveryOrgFixture(t)
	f.hearsAll(t)
	f.server.SetOrgReadsAtOnce(turns)
	var reading, most atomic.Int32
	f.store.reading = func(grn.GRN) {
		now := reading.Add(1)
		for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
		}
		time.Sleep(10 * time.Millisecond)
		reading.Add(-1)
	}

	got := make([]*httptest.ResponseRecorder, requests)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() { got[i] = f.do(t, "GET", "/me/chats", "", f.member) })
	}
	wg.Wait()

	for _, rec := range got {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Len(t, decodeBody[apigen.MyChatList](t, rec).Conversations, 3)
	}
	assert.LessOrEqual(t, most.Load(), int32(turns))
}

// TestListMyOrgMail_WhatIsOfNoOrganizationIsLeftOutWhereItFails holds
// that mail from an organization the reader left costs the list only
// itself, and that the answer says so.
func TestListMyOrgMail_WhatIsOfNoOrganizationIsLeftOutWhereItFails(t *testing.T) {
	for name, c := range map[string]struct {
		outside func(context.Context) error
		want    apigen.OrgReadState
	}{
		"it fails":      {func(context.Context) error { return errors.New("down") }, apigen.OrgReadUnavailable},
		"it takes long": {func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, apigen.OrgReadSlow},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEveryOrgFixture(t)
			// Mail asks the policy service nothing.
			f.decisions.ExpectedCalls = nil
			f.server.SetOrgReadWithin(50 * time.Millisecond)
			f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}, outside: c.outside})

			rec := f.do(t, "GET", "/me/org-mail", "", f.member)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			got := decodeBody[apigen.OrgMailList](t, rec)
			require.NotNil(t, got.OutsideOrgs)
			assert.Equal(t, c.want, *got.OutsideOrgs)
			assert.Len(t, *got.Orgs, 3)
		})
	}
}
