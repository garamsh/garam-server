package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

func get[T any](t *testing.T, f *everyOrgFixture, path string) T {
	t.Helper()
	rec := f.do(t, "GET", path, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[T](t, rec)
}

func readStates(orgs *apigen.OrgReads) map[string]apigen.OrgReadState {
	out := map[string]apigen.OrgReadState{}
	for _, o := range *orgs {
		out[o.Name] = o.State
	}
	return out
}

// TestListMyOrgMail_MergesEveryOrganizationAndReadsAFailedOneAgain holds
// the merge of mail, one organization's failure, and what a page with
// no more in any other part leaves the caller to ask it again with.
func TestListMyOrgMail_MergesEveryOrganizationAndReadsAFailedOneAgain(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.decisions.ExpectedCalls = nil
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mail := func(id string, of grn.GRN, hour int) orgevent.Mail {
		return orgevent.Mail{ID: id, Org: of, Sender: userGRNOf("admin-sub"), SentAt: at.Add(time.Duration(hour) * time.Hour)}
	}
	// Oldest first, as the fake keeps them.
	events := &memoryOrgEvents{
		orgs: &memoryOrgs{members: map[grn.GRN][]grn.GRN{}},
		mail: []orgevent.Mail{mail("k1", f.acme, 1), mail("k2", f.beta, 2), mail("k3", f.acme, 3)},
	}
	for _, o := range []grn.GRN{f.acme, f.beta, f.gamma} {
		events.orgs.members[o] = []grn.GRN{userGRNOf("member-sub")}
	}
	f.server.WithOrgEvents(events)
	ids := func(l apigen.OrgMailList) (out []string) {
		for _, m := range l.Mail {
			out = append(out, m.Id)
		}
		return out
	}

	assert.Equal(t, []string{"k3", "k2", "k1"}, ids(get[apigen.OrgMailList](t, f, "/me/org-mail")))

	first := get[apigen.OrgMailList](t, f, "/me/org-mail?pageSize=1")
	require.Equal(t, []string{"k3"}, ids(first))
	require.NotNil(t, first.NextPageToken)

	events.downIn = map[grn.GRN]error{f.beta: errors.New("down")}
	without := get[apigen.OrgMailList](t, f, "/me/org-mail?pageSize=1&pageToken="+*first.NextPageToken)
	require.Equal(t, []string{"k1"}, ids(without))
	assert.Nil(t, without.NextPageToken)
	assert.Equal(t, apigen.OrgReadUnavailable, readStates(without.Orgs)["beta"])

	events.downIn = nil
	again := get[apigen.OrgMailList](t, f, "/me/org-mail?pageSize=1&pageToken="+*first.NextPageToken+"&org="+f.beta.Identifier)
	assert.Equal(t, []string{"k2"}, ids(again))
}

func allowsAll(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

// everyCowork is a Cowork store holding pages in two of the fixture's
// organizations, read by the member.
func everyCowork(f *everyOrgFixture) *botCowork {
	store := newBotCowork()
	f.server.WithCowork(store)
	f.decisions.ExpectedCalls = nil
	// Maybe: which of the two ways of asking a list takes is its own.
	for _, c := range []*mock.Call{
		f.decisions.EXPECT().Evaluate(mock.Anything, mock.Anything).Return(policydecision.Decision{Allowed: true}, nil).Call,
		f.decisions.EXPECT().Evaluations(mock.Anything, mock.Anything).RunAndReturn(allowsAll).Call,
	} {
		c.Maybe()
	}
	return store
}

func TestListMyCoworkNotices_MergesEveryOrganizationAndLeavesOutOneThatFails(t *testing.T) {
	f := newEveryOrgFixture(t)
	store := everyCowork(f)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	notice := func(id string, of grn.GRN, hour int) document.Notice {
		return document.Notice{ID: id, Page: "page-" + id, Org: of, Kind: document.NoticeMentioned, At: at.Add(time.Duration(hour) * time.Hour)}
	}
	store.notices = []document.Notice{notice("n3", f.acme, 3), notice("n2", f.beta, 2), notice("n1", f.acme, 1)}
	ids := func(l apigen.CoworkNoticeList) (out []string) {
		for _, n := range l.Notices {
			out = append(out, n.Id)
		}
		return out
	}

	all := get[apigen.CoworkNoticeList](t, f, "/me/cowork/notices")
	assert.Equal(t, []string{"n3", "n2", "n1"}, ids(all))
	assert.Equal(t, 3, all.Unread)

	store.downIn = map[grn.GRN]error{f.beta: errors.New("down")}
	without := get[apigen.CoworkNoticeList](t, f, "/me/cowork/notices")
	assert.Equal(t, []string{"n3", "n1"}, ids(without))
	assert.Equal(t, 2, without.Unread)
	assert.Equal(t, apigen.OrgReadUnavailable, readStates(without.Orgs)["beta"])
	assert.Equal(t, apigen.OrgReadDone, readStates(without.Orgs)["acme"])
}

func TestListMyCoworkTasks_MergesEveryOrganizationAndLeavesOutOneThatFails(t *testing.T) {
	f := newEveryOrgFixture(t)
	store := everyCowork(f)
	me := userGRNOf("member-sub").String()
	store.inOrg = map[string]grn.GRN{}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, o := range []grn.GRN{f.acme, f.beta, f.acme} {
		id := []string{"t1", "t2", "t3"}[i]
		store.nodes[id] = document.Node{ID: id, Title: id, Kind: document.NodePage, Properties: document.PropertiesOf(cowork.Values{cowork.PropertyAssignee: cowork.Person(me), cowork.PropertyStatus: cowork.StatusValue(cowork.StatusDone)})}
		store.inOrg[id], store.doneAt[id] = o, at.Add(time.Duration(i)*time.Hour)
	}
	pages := func(l apigen.CoworkTaskList) (out []string) {
		for _, task := range l.Tasks {
			out = append(out, task.Page)
		}
		return out
	}

	all := get[apigen.CoworkTaskList](t, f, "/me/cowork/tasks/done")
	assert.Equal(t, []string{"t3", "t2", "t1"}, pages(all))

	store.downIn = map[grn.GRN]error{f.beta: errors.New("down")}
	without := get[apigen.CoworkTaskList](t, f, "/me/cowork/tasks/done")
	assert.Equal(t, []string{"t3", "t1"}, pages(without))
	assert.Equal(t, apigen.OrgReadUnavailable, readStates(without.Orgs)["beta"])
}
