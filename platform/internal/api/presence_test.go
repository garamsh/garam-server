package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// memoryPresence holds what the Postgres store holds, in the same
// terms: a participant, an active registered bot, a report and a work
// item belong to one organization. The store's own contract against
// Postgres is held by the integration suite.
type memoryPresence struct {
	participants map[grn.GRN]map[string]bool
	activeBots   map[grn.GRN]map[string]bool
	said         map[grn.GRN]map[string]presence.Said // by runner and participant
	items        map[grn.GRN][]presence.Item
	revisions    map[string]int64 // by runner
	// mu guards said, which a stream's board reads while a test writes.
	mu sync.Mutex
}

func (m *memoryPresence) Participant(_ context.Context, o grn.GRN, who string) (bool, error) {
	return m.participants[o][who], nil
}

func (m *memoryPresence) ActiveBot(_ context.Context, o grn.GRN, who string) (bool, error) {
	return m.activeBots[o][who], nil
}

func (m *memoryPresence) Report(_ context.Context, w presence.Word, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.said[w.Org] == nil {
		m.said[w.Org] = map[string]presence.Said{}
	}
	m.said[w.Org][w.Runner+" "+w.Who] = presence.Said{Who: w.Who, Since: now, Heard: now, Doing: w.Doing}
	return nil
}

func (m *memoryPresence) ReportPC(_ context.Context, p presence.PCReport, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	runner := p.Runner()
	if !p.Keeps(m.revisions[runner]) {
		return m.revisions[runner], nil
	}
	for _, b := range p.Bots {
		if m.said[b.Org] == nil {
			m.said[b.Org] = map[string]presence.Said{}
		}
		m.said[b.Org][runner+" "+b.Bot.String()] = presence.Said{Who: b.Bot.String(), Since: now, Heard: now, Doing: b.Doing}
	}
	m.revisions[runner] = p.Revision
	return p.Revision, nil
}

func (m *memoryPresence) OwnBots(_ context.Context, bots []grn.GRN, now time.Time) (map[grn.GRN]presence.Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[grn.GRN]presence.Status{}
	for _, s := range m.said[grn.GRN{}] {
		for _, e := range presence.Holding([]presence.Said{s}, now) {
			if g, err := grn.Parse(e.Who); err == nil && slices.Contains(bots, g) {
				out[g] = e.Status
			}
		}
	}
	return out, nil
}

func (m *memoryPresence) ActiveBots(_ context.Context, o grn.GRN, bots []grn.GRN) ([]grn.GRN, error) {
	var out []grn.GRN
	for _, b := range bots {
		if m.activeBots[o][b.String()] {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryPresence) Entries(_ context.Context, o grn.GRN, now time.Time) ([]presence.Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var said []presence.Said
	for _, s := range m.said[o] {
		if m.participants[o][s.Who] {
			said = append(said, s)
		}
	}
	return presence.Holding(said, now), nil
}

func (m *memoryPresence) Give(_ context.Context, o grn.GRN, givenBy string, d presence.Draft) (presence.Item, error) {
	n := len(m.items[o]) + 1
	at := time.Unix(int64(n), 0).UTC()
	i := presence.Item{
		ID: "w-" + strconv.Itoa(n), Assignee: d.Assignee, GivenBy: givenBy, Title: d.Title, Context: d.Context,
		State: presence.Working, CreatedAt: at, UpdatedAt: at,
	}
	m.items[o] = append(m.items[o], i)
	return i, nil
}

func (m *memoryPresence) Items(_ context.Context, o grn.GRN, assignee string) ([]presence.Item, error) {
	var out []presence.Item
	for _, i := range m.items[o] {
		if i.Assignee == assignee {
			out = append(out, i)
		}
	}
	return out, nil
}

func (m *memoryPresence) Item(_ context.Context, o grn.GRN, id string) (presence.Item, error) {
	for _, i := range m.items[o] {
		if i.ID == id {
			return i, nil
		}
	}
	return presence.Item{}, presence.ErrNoItem
}

func (m *memoryPresence) Change(_ context.Context, o grn.GRN, id string, s presence.State) (presence.Item, error) {
	for k, i := range m.items[o] {
		if i.ID == id {
			m.items[o][k].State = s
			return m.items[o][k], nil
		}
	}
	return presence.Item{}, presence.ErrNoItem
}

type presenceFixture struct {
	*registrationFixture
	store *memoryPresence
	bot   string
	// hosts is who the policy service lets run each bot of the store,
	// iam:bot.pc-host on it: the link the platform writes for its owner.
	hosts map[grn.GRN]grn.GRN
}

func newPresenceFixture(t *testing.T) *presenceFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	o := orgGRNOf(f.slug)
	bot := "grn:" + f.slug + "/iam/bot/ops"
	store := &memoryPresence{
		participants: map[grn.GRN]map[string]bool{o: {
			userGRNOf("admin-sub").String(): true, userGRNOf("member-sub").String(): true,
			userGRNOf("reader-sub").String(): true, bot: true,
		}},
		activeBots: map[grn.GRN]map[string]bool{o: {bot: true}},
		said:       map[grn.GRN]map[string]presence.Said{},
		items:      map[grn.GRN][]presence.Item{},
		revisions:  map[string]int64{},
	}
	f.server.WithPresence(store)
	for _, sub := range []string{"admin-sub", "member-sub", "reader-sub"} {
		for _, a := range []string{org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate,
			org.ActionOrgMemberList, org.ActionBotRead} {
			f.allowed[permission{userGRNOf(sub), a}] = true
		}
	}
	p := &presenceFixture{
		registrationFixture: f, store: store, bot: bot,
		hosts: map[grn.GRN]grn.GRN{mustGRN(t, bot): userGRNOf("member-sub")},
	}
	f.grants = func(q policydecision.Question) bool {
		return q.Action == org.ActionBotPcHost && p.hosts[q.Resource] == q.Subject
	}
	return p
}

func (f *presenceFixture) statuses(t *testing.T, who *http.Cookie, path string) map[string]apigen.PresenceState {
	t.Helper()
	rec := f.do(t, "GET", path, "", who)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := map[string]apigen.PresenceState{}
	for _, e := range decodeBody[apigen.PresenceList](t, rec).Entries {
		out[e.Who] = e.Status
	}
	return out
}

func TestPresence_AMemberReportsTheirOwnStatusAndEveryoneReadsIt(t *testing.T) {
	f := newPresenceFixture(t)
	member, admin := userGRNOf("member-sub").String(), userGRNOf("admin-sub").String()

	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.member).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"away"}`, f.admin).Code)

	got := f.statuses(t, f.reader, f.path("/presence"))
	assert.Equal(t, apigen.PresenceOnline, got[member])
	assert.Equal(t, apigen.PresenceAway, got[admin])
	assert.NotContains(t, got, userGRNOf("reader-sub").String(), "one who never reported is not listed")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.path("/presence"), `{"status":"busy"}`, f.member).Code)
}

func TestPresence_AReportHoldsOnlyWhileItIsFresh(t *testing.T) {
	f := newPresenceFixture(t)
	member := userGRNOf("member-sub").String()
	long := time.Now().Add(-presence.TTL - time.Second)
	f.store.said[orgGRNOf(f.slug)] = map[string]presence.Said{
		"gone": {Who: member, Since: long, Heard: long, Doing: presence.Doing{Status: presence.Online}},
	}
	assert.Equal(t, apigen.PresenceOffline, f.statuses(t, f.admin, f.path("/presence"))[member], "an old report is offline")

	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"offline"}`, f.member).Code)
	assert.Equal(t, apigen.PresenceOffline, f.statuses(t, f.admin, f.path("/presence"))[member], "and so is one who said so")
}

// A client of before refuses a word it does not know, so a bot at work
// is online to it (ADR-0395 decision 4).
func TestPresence_ABotAtWorkIsListedOnline(t *testing.T) {
	f := newPresenceFixture(t)
	o := orgGRNOf(f.slug)
	require.NoError(t, f.store.Report(context.Background(), presence.BotWord(o, mustGRN(t, f.bot), presence.Doing{Status: presence.AtWork}), time.Now()))
	assert.Equal(t, apigen.PresenceOnline, f.statuses(t, f.reader, f.path("/presence"))[f.bot])
}

// Each session is a runner of its own, so one that says it is gone
// leaves what another says (ADR-0395 decision 1).
func TestPresence_AnotherSessionKeepsAMemberOnline(t *testing.T) {
	f := newPresenceFixture(t)
	o, member := orgGRNOf(f.slug), userGRNOf("member-sub")
	require.NoError(t, f.store.Report(context.Background(), presence.PersonWord(o, member, "another", presence.Online), time.Now()))
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"offline"}`, f.member).Code)
	assert.Equal(t, apigen.PresenceOnline, f.statuses(t, f.reader, f.path("/presence"))[member.String()])
}

func TestPresence_AMemberReportsForTheirOwnBotAndNoOneElses(t *testing.T) {
	f := newPresenceFixture(t)
	body := `{"status":"online","who":"` + f.bot + `"}`
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), body, f.member).Code, "the bot's owner reports for it")
	assert.Equal(t, apigen.PresenceOnline, f.statuses(t, f.reader, f.path("/presence"))[f.bot])

	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.path("/presence"), body, f.admin).Code, "an administrator does not report for another's bot")
	other := `{"status":"online","who":"` + userGRNOf("admin-sub").String() + `"}`
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.path("/presence"), other, f.member).Code, "nor for a person")
}

func TestPresence_ThePolicyDecidesWhoActsForABotNotItsOwnership(t *testing.T) {
	f := newPresenceFixture(t)
	bot := mustGRN(t, f.bot)
	report := `{"status":"online","who":"` + f.bot + `"}`
	rec := f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+f.bot+`","title":"t"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	item := f.path("/work-items/" + decodeBody[apigen.WorkItem](t, rec).Id)

	// The policy service no longer lets the owner run the bot: the
	// owner neither reports for it nor moves its work.
	delete(f.hosts, bot)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.path("/presence"), report, f.member).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PATCH", item, `{"state":"waiting"}`, f.member).Code)

	// It lets another member run it, who owns nothing: they do both.
	f.hosts[bot] = userGRNOf("reader-sub")
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), report, f.reader).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", item, `{"state":"waiting"}`, f.reader).Code)

	// A grant on a bot that is not an active registered bot reaches
	// nothing: the store answers which bots there are.
	delete(f.store.activeBots[orgGRNOf(f.slug)], f.bot)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.path("/presence"), report, f.reader).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PATCH", item, `{"state":"done"}`, f.reader).Code)
}

func TestPresence_OnlyAMemberWithTheActionReadsAndReports(t *testing.T) {
	f := newPresenceFixture(t)
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionPresenceReport})
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/presence"), "", f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.reader).Code, "reading is not reporting")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/presence"), "", f.nobody).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.path("/presence"), "").Code)
}

func TestWork_AMemberGivesWorkAndAnyoneReadsWhatAParticipantHolds(t *testing.T) {
	f := newPresenceFixture(t)
	admin := userGRNOf("admin-sub").String()

	rec := f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+f.bot+`","title":"  Review the release notes ","context":"garam release › Deliver"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	given := decodeBody[apigen.WorkItem](t, rec)
	assert.Equal(t, apigen.WorkStateWorking, given.State)
	assert.Equal(t, "Review the release notes", given.Title)
	assert.Equal(t, admin, given.GivenBy, "the giver is the caller, whoever the body says")
	assert.Equal(t, "garam release › Deliver", *given.Context)

	rec = f.do(t, "GET", f.path("/work-items?assignee="+f.bot), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.WorkItemList](t, rec).Items, 1)
	rec = f.do(t, "GET", f.path("/work-items?assignee="+admin), "", f.reader)
	assert.Empty(t, decodeBody[apigen.WorkItemList](t, rec).Items)
}

func TestWork_ARefusedDraftIsKeptNowhere(t *testing.T) {
	f := newPresenceFixture(t)
	for name, body := range map[string]string{
		"no title":          `{"assignee":"` + f.bot + `","title":"  "}`,
		"a long title":      `{"assignee":"` + f.bot + `","title":"` + repeat("a", 201) + `"}`,
		"a long context":    `{"assignee":"` + f.bot + `","title":"t","context":"` + repeat("a", 201) + `"}`,
		"a control char":    `{"assignee":"` + f.bot + `","title":"a\u0007b"}`,
		"a stranger":        `{"assignee":"grn:` + f.slug + `/iam/user/nobody","title":"t"}`,
		"a group of nobody": `{"assignee":"not a grn","title":"t"}`,
	} {
		rec := f.do(t, "POST", f.path("/work-items"), body, f.admin)
		assert.GreaterOrEqual(t, rec.Code, 400, name)
		assert.Less(t, rec.Code, 500, name)
	}
	assert.Empty(t, f.store.items[orgGRNOf(f.slug)])
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/work-items?assignee=grn:"+f.slug+"/iam/user/nobody"), "", f.admin).Code)
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}

func TestWork_OnlyTheAssigneeTheGiverOrTheBotsOwnerMovesAnItem(t *testing.T) {
	f := newPresenceFixture(t)
	member := userGRNOf("member-sub").String()
	given := func(assignee string) string {
		rec := f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+assignee+`","title":"t"}`, f.admin)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		return decodeBody[apigen.WorkItem](t, rec).Id
	}
	move := func(id string, who *http.Cookie) int {
		return f.do(t, "PATCH", f.path("/work-items/"+id), `{"state":"waiting"}`, who).Code
	}

	toMember := given(member)
	assert.Equal(t, http.StatusOK, move(toMember, f.member), "the assignee")
	assert.Equal(t, http.StatusOK, move(toMember, f.admin), "the giver")
	assert.Equal(t, http.StatusNotFound, move(toMember, f.reader), "nobody else")

	toBot := given(f.bot)
	assert.Equal(t, http.StatusOK, move(toBot, f.member), "the bot's owner")
	assert.Equal(t, http.StatusNotFound, move(toBot, f.reader))
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PATCH", f.path("/work-items/"+toBot), `{"state":"stuck"}`, f.member).Code)
	assert.Equal(t, http.StatusNotFound, move("w-99", f.member))
}

func TestWork_AGiverOrAssigneeStillMovesAnItemWhoseAssigneeHasLeft(t *testing.T) {
	f := newPresenceFixture(t)
	member := userGRNOf("member-sub").String()
	rec := f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+member+`","title":"t"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	id := decodeBody[apigen.WorkItem](t, rec).Id

	delete(f.store.participants[orgGRNOf(f.slug)], member)

	move := func(who *http.Cookie) int {
		return f.do(t, "PATCH", f.path("/work-items/"+id), `{"state":"done"}`, who).Code
	}
	assert.Equal(t, http.StatusOK, move(f.admin), "the giver moves it after the assignee left (ADR-0278 decision 6)")
	assert.Equal(t, http.StatusNotFound, move(f.reader), "and nobody else does")
}

func TestWork_OnlyAMemberWithTheActionReadsGivesAndMoves(t *testing.T) {
	f := newPresenceFixture(t)
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionWorkGive})
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionWorkUpdate})
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/work-items?assignee="+f.bot), "", f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+f.bot+`","title":"t"}`, f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/work-items/w-1"), `{"state":"done"}`, f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/work-items?assignee="+f.bot), "", f.nobody).Code)
}

func TestPresenceAndWork_AnotherOrganizationReadsAndWritesNothingOfThisOne(t *testing.T) {
	f := newPresenceFixture(t)
	admin := userGRNOf("admin-sub").String()
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.admin).Code)
	rec := f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+f.bot+`","title":"ours"}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code)
	ours := decodeBody[apigen.WorkItem](t, rec).Id

	other := f.sessionCookieFor(t, "other-sub", "Other")
	theirs := createOrg(t, f.fixture, other, "globex")
	for _, a := range []string{org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate,
		org.ActionOrgMemberList, org.ActionBotRead} {
		f.allowed[permission{userGRNOf("other-sub"), a}] = true
	}
	f.store.participants[orgGRNOf(theirs)] = map[string]bool{userGRNOf("other-sub").String(): true}
	own := "/orgs/" + theirs

	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/presence"), "", other).Code, "a non-member reads none of ours")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/work-items?assignee="+f.bot), "", other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/work-items"), `{"assignee":"`+f.bot+`","title":"x"}`, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/work-items/"+ours), `{"state":"done"}`, other).Code)

	assert.Empty(t, f.statuses(t, other, own+"/presence"), "their own list holds none of ours")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", own+"/work-items?assignee="+admin, "", other).Code, "our member is not theirs to read")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/work-items", `{"assignee":"`+f.bot+`","title":"x"}`, other).Code, "nor our bot to give work")
	assert.Equal(t, http.StatusNotFound, f.do(t, "PATCH", own+"/work-items/"+ours, `{"state":"done"}`, other).Code, "nor our item to move")
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", own+"/presence", `{"status":"online","who":"`+f.bot+`"}`, other).Code, "nor our bot to report for")
	assert.Len(t, f.store.items[orgGRNOf(f.slug)], 1)
	assert.Equal(t, presence.Working, f.store.items[orgGRNOf(f.slug)][0].State)
}

func TestPresence_ARegisteredBotReportsForItselfWithItsOwnCredential(t *testing.T) {
	f := newPresenceFixture(t)
	bot, token := f.activeBot(t)
	o := orgGRNOf(f.slug)
	f.store.participants[o][bot.Grn] = true
	f.store.activeBots[o][bot.Grn] = true
	path := f.botPath(bot, "/presence")

	assert.Equal(t, http.StatusNoContent, f.bearerDo(t, "PUT", path, `{"status":"online"}`, token).Code)
	assert.Equal(t, apigen.PresenceOnline, f.statuses(t, f.admin, f.path("/presence"))[bot.Grn])

	assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "PUT", path, `{"status":"busy"}`, token).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PUT", path, `{"status":"away"}`, f.member).Code,
		"the owner's session does not report as the bot")
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PUT", path, `{"status":"away"}`, f.admin).Code)

	// A registration that is no longer active is not found, whatever
	// the credential still says.
	delete(f.store.activeBots[o], bot.Grn)
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "PUT", path, `{"status":"online"}`, token).Code)
}

func TestPresence_ARegisteredBotsCredentialReportsForNoOtherBotOrOrganization(t *testing.T) {
	f := newPresenceFixture(t)
	bot, token := f.activeBot(t)
	o := orgGRNOf(f.slug)
	f.store.participants[o][bot.Grn] = true
	f.store.activeBots[o][bot.Grn] = true

	// A second active bot of the same organization, with its own
	// credential.
	other := f.request(t, strings.Replace(offerBody, "Reviewer", "Auditor", 1))
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(other, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	rec := f.do(t, "POST", f.botPath(other, "/credential"), "", f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	otherToken := decodeBody[apigen.RegisteredBotCredential](t, rec).Token
	f.store.participants[o][other.Grn] = true
	f.store.activeBots[o][other.Grn] = true

	body := `{"status":"online"}`
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "PUT", f.botPath(bot, "/presence"), body, otherToken).Code,
		"another bot's credential is not found at this bot's path")
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "PUT", f.botPath(other, "/presence"), body, token).Code)
	assert.NotContains(t, f.statuses(t, f.admin, f.path("/presence")), bot.Grn, "and nothing was written for either")
	assert.NotContains(t, f.statuses(t, f.admin, f.path("/presence")), other.Grn)

	// The same credential at another organization's path.
	elsewhere := createOrg(t, f.fixture, f.admin, "elsewhere")
	slug := bot.Grn[len("grn:"+f.slug+"/iam/bot/"):]
	assert.Equal(t, http.StatusNotFound,
		f.bearerDo(t, "PUT", "/orgs/"+elsewhere+"/registered-bots/"+slug+"/presence", body, token).Code)
	assert.Empty(t, f.store.said[orgGRNOf(elsewhere)])

	// No credential, an empty one, a wrong scheme and one that is not a
	// bot's.
	for name, header := range map[string]string{
		"none": "", "empty bearer": "Bearer ", "basic": "Basic " + token, "not a bot credential": "Bearer not-a-credential",
	} {
		req := httptest.NewRequest("PUT", versioned(f.botPath(bot, "/presence")), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, name)
	}
	assert.NotContains(t, f.statuses(t, f.admin, f.path("/presence")), bot.Grn)
}

// onePage is the Cowork store of one page, the only method a status
// reads of it, which counts its reads and fails them with err.
type onePage struct {
	document.NodeStore
	node  document.Node
	reads *atomic.Int32
	err   error
}

func (p onePage) PageTitles(_ context.Context, _ grn.GRN, ids []string) (map[string]string, error) {
	if p.reads != nil {
		p.reads.Add(1)
	}
	if p.err != nil || !slices.Contains(ids, p.node.ID) {
		return nil, p.err
	}
	return map[string]string{p.node.ID: p.node.Title}, nil
}

const pageInHand = "0199c1a0-0000-7000-8000-000000000001"

func TestPresence_WhoAsksForWorkingIsToldThePageTheyMayRead(t *testing.T) {
	f := newPresenceFixture(t)
	o := orgGRNOf(f.slug)
	f.server.WithCowork(onePage{node: document.Node{ID: pageInHand, Title: strings.Repeat("t", 101)}})
	require.NoError(t, f.store.Report(context.Background(),
		presence.BotWord(o, mustGRN(t, f.bot), presence.Doing{Status: presence.AtWork, Page: pageInHand}), time.Now()))
	entry := func(who *http.Cookie) apigen.PresenceEntry {
		rec := f.do(t, "GET", f.path("/presence?states=working"), "", who)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		entries := decodeBody[apigen.PresenceList](t, rec).Entries
		require.Len(t, entries, 1)
		return entries[0]
	}
	page := grn.New(o.Identifier, "document", pageInHand)
	f.grants = func(q policydecision.Question) bool {
		return q.Action == org.ActionDocumentRead && q.Resource == page && q.Subject == userGRNOf("member-sub")
	}

	got := entry(f.member)
	assert.Equal(t, apigen.PresenceWorking, got.Status)
	assert.NotNil(t, got.Since)
	require.NotNil(t, got.Work)
	assert.Equal(t, strings.Repeat("t", 100), got.Work.Title)

	got = entry(f.reader)
	assert.Equal(t, apigen.PresenceWorking, got.Status)
	assert.Nil(t, got.Work, "one who may not read the page is told of none")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", f.path("/presence?states=busy"), "", f.member).Code)
}

func TestPresence_APageWhoseTitleIsNotReadCostsItsEntryThePageAlone(t *testing.T) {
	f := newPresenceFixture(t)
	o := orgGRNOf(f.slug)
	f.server.WithCowork(onePage{err: errors.New("the store is away")})
	require.NoError(t, f.store.Report(context.Background(),
		presence.BotWord(o, mustGRN(t, f.bot), presence.Doing{Status: presence.AtWork, Page: pageInHand}), time.Now()))
	f.grants = func(q policydecision.Question) bool { return q.Action == org.ActionDocumentRead }

	rec := f.do(t, "GET", f.path("/presence?states=working"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	entries := decodeBody[apigen.PresenceList](t, rec).Entries
	require.Len(t, entries, 1)
	assert.Equal(t, apigen.PresenceWorking, entries[0].Status)
	assert.Nil(t, entries[0].Work)
}

func TestPresence_APagesTitleIsReadOnceForAllWhoAskAndItsReadingAskedOfEach(t *testing.T) {
	f := newPresenceFixture(t)
	o := orgGRNOf(f.slug)
	var reads atomic.Int32
	f.server.WithCowork(onePage{node: document.Node{ID: pageInHand, Title: "Plans"}, reads: &reads})
	require.NoError(t, f.store.Report(context.Background(),
		presence.BotWord(o, mustGRN(t, f.bot), presence.Doing{Status: presence.AtWork, Page: pageInHand}), time.Now()))
	f.grants = func(q policydecision.Question) bool {
		return q.Action == org.ActionDocumentRead && q.Subject == userGRNOf("member-sub")
	}
	work := func(who *http.Cookie) *apigen.PresenceWork {
		rec := f.do(t, "GET", f.path("/presence?states=working"), "", who)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		entries := decodeBody[apigen.PresenceList](t, rec).Entries
		require.Len(t, entries, 1)
		return entries[0].Work
	}

	require.NotNil(t, work(f.member))
	require.NotNil(t, work(f.member))
	assert.Nil(t, work(f.reader), "a title held is not one who may not read the page")
	assert.Equal(t, int32(1), reads.Load())
}

func TestPresenceStream_OneCallerHoldsAFewStreamsAtMost(t *testing.T) {
	f := newPresenceFixture(t)
	f.server.WithPresenceStream(presence.NewBoard(f.store, toldChanges(nil), time.Millisecond), time.Hour, time.Hour)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	open := func(who *http.Cookie) (int, func()) {
		ctx, end := context.WithCancel(ctx)
		req, err := http.NewRequestWithContext(ctx, "GET", server.URL+versioned(f.path("/presence/stream")), nil)
		require.NoError(t, err)
		req.AddCookie(who)
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		closed := func() { end(); _ = res.Body.Close() }
		t.Cleanup(closed)
		return res.StatusCode, closed
	}

	var first func()
	for range 8 {
		status, closed := open(f.member)
		require.Equal(t, http.StatusOK, status)
		if first == nil {
			first = closed
		}
	}
	status, _ := open(f.member)
	assert.Equal(t, http.StatusTooManyRequests, status)
	status, _ = open(f.reader)
	assert.Equal(t, http.StatusOK, status, "another caller's are their own")

	first()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		status, closed := open(f.member)
		closed()
		assert.Equal(c, http.StatusOK, status)
	}, 5*time.Second, 20*time.Millisecond, "a stream that ended is given back")
}

func TestPresence_WhomTheCallerMayNotReadIsLeftOut(t *testing.T) {
	f := newPresenceFixture(t)
	admin := userGRNOf("admin-sub").String()
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.admin).Code)
	require.Equal(t, http.StatusNoContent,
		f.do(t, "PUT", f.path("/presence"), `{"status":"online","who":"`+f.bot+`"}`, f.member).Code)

	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionOrgMemberList})
	got := f.statuses(t, f.reader, f.path("/presence"))
	assert.Contains(t, got, f.bot)
	assert.NotContains(t, got, admin)

	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionBotRead})
	assert.Empty(t, f.statuses(t, f.reader, f.path("/presence")))
}

func TestRunner_APCKeepsTheBotsItMayReportAndNamesTheRest(t *testing.T) {
	f := newPresenceFixture(t)
	f.server.WithBotRecords(&memoryBotRecords{}, nil)
	stranger := "grn:" + f.slug + "/iam/bot/other"
	body := `{"revision":1,"changes":[{"bot":"` + f.bot + `","status":"working"},` +
		`{"bot":"` + stranger + `","status":"online"}]}`

	rec := f.do(t, "PUT", "/me/runner", body, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.RunnerState](t, rec)
	assert.Equal(t, int64(1), got.Revision)
	assert.Equal(t, []string{stranger}, got.Refused)
	assert.False(t, got.Errands)
	states := f.statuses(t, f.reader, f.path("/presence?states=working"))
	assert.Equal(t, apigen.PresenceWorking, states[f.bot])
	assert.NotContains(t, states, stranger)

	rec = f.do(t, "PUT", "/me/runner", `{"revision":7,"changes":[{"bot":"`+f.bot+`","status":"online"}]}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, int64(1), decodeBody[apigen.RunnerState](t, rec).Revision, "a gap is not kept")

	for name, refused := range map[string]string{
		"no revision":          `{"changes":[]}`,
		"a page of a bot idle": `{"revision":2,"changes":[{"bot":"` + f.bot + `","status":"online","page":"` + pageInHand + `"}]}`,
		"no GRN":               `{"revision":2,"changes":[{"bot":"ops","status":"online"}]}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", "/me/runner", refused, f.member).Code, name)
	}
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PUT", "/me/runner", `{"revision":1}`).Code)
}

// TestPresenceStream_OneCallerHoldsSoManyOfEveryOrganizationTogether
// holds the bound over all of a caller's streams, which those of eight
// organizations reach.
func TestPresenceStream_OneCallerHoldsSoManyOfEveryOrganizationTogether(t *testing.T) {
	server := (&api.Server{}).WithPresenceStream(nil, time.Hour, time.Hour)
	who := userGRNOf("member-sub")
	var release func()
	for n := range 8 {
		for range 8 {
			held, ok := server.HoldPresenceStream(who, orgGRNOf("org"+strconv.Itoa(n)))
			require.True(t, ok)
			release = held
		}
	}
	_, ok := server.HoldPresenceStream(who, orgGRNOf("one-more"))
	assert.False(t, ok)
	release()
	_, ok = server.HoldPresenceStream(who, orgGRNOf("one-more"))
	assert.True(t, ok, "one given back is one to hold")
}

// toldChanges is the feed of a test: it marks its one follower when
// told.
type toldChanges chan struct{}

func (c toldChanges) Follow(grn.GRN) (<-chan struct{}, func()) { return c, func() {} }

func TestPresenceStream_ListsThenTellsWhatChangesAndWhatMayNoLongerBeRead(t *testing.T) {
	f := newPresenceFixture(t)
	changes := toldChanges(make(chan struct{}, 1))
	f.server.WithPresenceStream(presence.NewBoard(f.store, changes, time.Millisecond), time.Hour, 20*time.Millisecond)
	member, reader := userGRNOf("member-sub").String(), userGRNOf("reader-sub")
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.member).Code)
	// What the reader may read is taken away while the stream is open.
	var noBots, noPresence atomic.Bool
	delete(f.allowed, permission{reader, org.ActionBotRead})
	delete(f.allowed, permission{reader, org.ActionPresenceRead})
	f.grants = func(q policydecision.Question) bool {
		return q.Subject == reader && (q.Action == org.ActionBotRead && !noBots.Load() ||
			q.Action == org.ActionPresenceRead && !noPresence.Load())
	}

	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+versioned(f.path("/presence/stream")), nil)
	require.NoError(t, err)
	req.AddCookie(f.reader)
	res, err := server.Client().Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	lines := bufio.NewScanner(res.Body)
	next := func(event string, into any) {
		for lines.Scan() {
			if lines.Text() != "event: "+event {
				continue
			}
			require.True(t, lines.Scan())
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(lines.Text(), "data: ")), into))
			return
		}
		require.FailNow(t, "the stream ended before "+event, "%v", lines.Err())
	}

	var list apigen.PresenceList
	next("list", &list)
	require.Len(t, list.Entries, 1)
	assert.Equal(t, member, list.Entries[0].Who)

	require.NoError(t, f.store.Report(ctx,
		presence.BotWord(orgGRNOf(f.slug), mustGRN(t, f.bot), presence.Doing{Status: presence.AtWork}), time.Now()))
	changes <- struct{}{}
	var change apigen.PresenceChange
	next("change", &change)
	require.Len(t, change.Entries, 1, "only what changed")
	assert.Equal(t, f.bot, change.Entries[0].Who)
	assert.Equal(t, apigen.PresenceWorking, change.Entries[0].Status)

	noBots.Store(true)
	next("change", &change)
	assert.Equal(t, []string{f.bot}, change.Gone)

	noPresence.Store(true)
	for lines.Scan() {
	}
	require.NoError(t, ctx.Err(), "the stream ends where reading presence is refused")
}

func TestPresenceStream_AnOrganizationTheCallerIsNotInIsNotFound(t *testing.T) {
	f := newPresenceFixture(t)
	f.server.WithPresenceStream(presence.NewBoard(f.store, toldChanges(nil), time.Millisecond), time.Hour, time.Hour)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/presence/stream"), "", f.nobody).Code)
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionPresenceRead})
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/presence/stream"), "", f.reader).Code)
}
