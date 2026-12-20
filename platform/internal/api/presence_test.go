package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/grn"
)

// memoryPresence holds what the Postgres store holds, in the same
// terms: a participant, an active registered bot, a report and a work
// item belong to one organization. The store's own contract against Postgres is
// held by the integration suite.
type memoryPresence struct {
	participants map[grn.GRN]map[string]bool
	activeBots   map[grn.GRN]map[string]bool
	entries      map[grn.GRN]map[string]presence.Entry
	items        map[grn.GRN][]presence.Item
	refused      int // reports the write floor turned away
}

func (m *memoryPresence) Participant(_ context.Context, o grn.GRN, who string) (bool, error) {
	return m.participants[o][who], nil
}

func (m *memoryPresence) ActiveBot(_ context.Context, o grn.GRN, who string) (bool, error) {
	return m.activeBots[o][who], nil
}

func (m *memoryPresence) Report(_ context.Context, o grn.GRN, who string, s presence.Status, now time.Time) error {
	if m.entries[o] == nil {
		m.entries[o] = map[string]presence.Entry{}
	}
	if old, ok := m.entries[o][who]; ok {
		gap := presence.MinGap
		if old.Status != s {
			gap = presence.MinChangeGap
		}
		if now.Sub(old.SeenAt) < gap {
			m.refused++
			return nil
		}
	}
	m.entries[o][who] = presence.Entry{Who: who, Status: s, SeenAt: now}
	return nil
}

func (m *memoryPresence) Entries(_ context.Context, o grn.GRN) ([]presence.Entry, error) {
	var out []presence.Entry
	for who, e := range m.entries[o] {
		if m.participants[o][who] {
			out = append(out, e)
		}
	}
	return out, nil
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
		entries:    map[grn.GRN]map[string]presence.Entry{},
		items:      map[grn.GRN][]presence.Item{},
	}
	f.server.WithPresence(store)
	for _, sub := range []string{"admin-sub", "member-sub", "reader-sub"} {
		for _, a := range []string{org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate} {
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

func (f *presenceFixture) statuses(t *testing.T, who *http.Cookie, path string) map[string]apigen.PresenceStatus {
	t.Helper()
	rec := f.do(t, "GET", path, "", who)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := map[string]apigen.PresenceStatus{}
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
	assert.Equal(t, apigen.Online, got[member])
	assert.Equal(t, apigen.Away, got[admin])
	assert.NotContains(t, got, userGRNOf("reader-sub").String(), "one who never reported is not listed")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.path("/presence"), `{"status":"busy"}`, f.member).Code)
}

func TestPresence_AReportHoldsOnlyWhileItIsFresh(t *testing.T) {
	f := newPresenceFixture(t)
	member := userGRNOf("member-sub").String()
	f.store.entries[orgGRNOf(f.slug)] = map[string]presence.Entry{
		member: {Who: member, Status: presence.Online, SeenAt: time.Now().Add(-presence.TTL - time.Second)},
	}
	assert.Equal(t, apigen.Offline, f.statuses(t, f.admin, f.path("/presence"))[member], "an old report is offline")

	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"offline"}`, f.member).Code)
	assert.Equal(t, apigen.Offline, f.statuses(t, f.admin, f.path("/presence"))[member], "and so is one who said so")
}

func TestPresence_AMemberReportsForTheirOwnBotAndNoOneElses(t *testing.T) {
	f := newPresenceFixture(t)
	body := `{"status":"online","who":"` + f.bot + `"}`
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), body, f.member).Code, "the bot's owner reports for it")
	assert.Equal(t, apigen.Online, f.statuses(t, f.reader, f.path("/presence"))[f.bot])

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
	for _, a := range []string{org.ActionPresenceRead, org.ActionPresenceReport, org.ActionWorkRead, org.ActionWorkGive, org.ActionWorkUpdate} {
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

func TestPresence_AReportComingSoonerThanTheFloorChangesNothing(t *testing.T) {
	f := newPresenceFixture(t)
	member := userGRNOf("member-sub").String()
	org := orgGRNOf(f.slug)

	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.member).Code)
	first := f.store.entries[org][member].SeenAt

	// The same status again at once is accepted and writes nothing.
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.member).Code)
	assert.Equal(t, 1, f.store.refused)
	assert.Equal(t, first, f.store.entries[org][member].SeenAt)

	// A change of status inside the change floor is turned away too.
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"away"}`, f.member).Code)
	assert.Equal(t, 2, f.store.refused)
	assert.Equal(t, apigen.Online, f.statuses(t, f.admin, f.path("/presence"))[member])

	// Once the last write is older than the floor a report lands again.
	f.store.entries[org][member] = presence.Entry{Who: member, Status: presence.Online, SeenAt: time.Now().Add(-presence.MinGap - time.Second)}
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", f.path("/presence"), `{"status":"online"}`, f.member).Code)
	assert.True(t, f.store.entries[org][member].SeenAt.After(first.Add(-time.Second)))
	assert.Equal(t, 2, f.store.refused)
}

func TestPresence_ARegisteredBotReportsForItselfWithItsOwnCredential(t *testing.T) {
	f := newPresenceFixture(t)
	bot, token := f.activeBot(t)
	o := orgGRNOf(f.slug)
	f.store.participants[o][bot.Grn] = true
	f.store.activeBots[o][bot.Grn] = true
	path := f.botPath(bot, "/presence")

	assert.Equal(t, http.StatusNoContent, f.bearerDo(t, "PUT", path, `{"status":"online"}`, token).Code)
	assert.Equal(t, apigen.Online, f.statuses(t, f.admin, f.path("/presence"))[bot.Grn])

	assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "PUT", path, `{"status":"busy"}`, token).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PUT", path, `{"status":"away"}`, f.member).Code,
		"the owner's session does not report as the bot")
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "PUT", path, `{"status":"away"}`, f.admin).Code)

	// The write floor holds for a bot as for a member.
	assert.Equal(t, http.StatusNoContent, f.bearerDo(t, "PUT", path, `{"status":"online"}`, token).Code)
	assert.Equal(t, 1, f.store.refused)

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

	// A second active bot of the same organization, with its own credential.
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
	assert.Empty(t, f.store.entries[orgGRNOf(elsewhere)])

	// No credential, an empty one, a wrong scheme and one that is not a bot's.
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
