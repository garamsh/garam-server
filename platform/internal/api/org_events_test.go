package api_test

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/grn"
)

// memoryOrgEvents holds what the Postgres store holds, in the same
// terms: an event and a mail belong to one organization, and a send
// reaches the members the organization has when it is sent. The store's
// own contract against Postgres is held by the integration suite.
type memoryOrgEvents struct {
	orgs   *memoryOrgs
	events []orgevent.Event
	mail   []orgevent.Mail
	// outside, where set, answers in place of the mail of organizations
	// the reader is not an active member of.
	outside func(context.Context) error
	// downIn fails the mail of one organization.
	downIn map[grn.GRN]error
}

// memoryOrgs is the members the fake sends to.
type memoryOrgs struct{ members map[grn.GRN][]grn.GRN }

// olderThan is the store's cursor: strictly older by time, and at the
// same instant by id. The zero cursor is the start.
func olderThan(at time.Time, id string, after listfilter.Cursor) bool {
	if after.IsZero() {
		return true
	}
	before, err := after.Time()
	if err != nil {
		return false
	}
	return at.Before(before) || (at.Equal(before) && id < after.ID)
}

func (m *memoryOrgEvents) Events(_ context.Context, _ grn.GRN, f listfilter.Filter) ([]orgevent.Event, error) {
	if _, err := pgxtype.BeforeTime(f.After); err != nil {
		return nil, err
	}
	var out []orgevent.Event
	for _, e := range m.events {
		if olderThan(e.At, e.ID, f.After) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (m *memoryOrgEvents) SendMail(_ context.Context, o, sender grn.GRN, subject, body string) (orgevent.Mail, error) {
	n := len(m.mail) + 1
	k := orgevent.Mail{
		ID: "k-" + strconv.Itoa(n), Org: o, OrgName: "acme", Sender: sender, SenderName: "Admin",
		Subject: subject, Body: body, SentAt: time.Now().UTC().Add(-time.Duration(10-n) * time.Second), Recipients: len(m.orgs.members[o]),
	}
	m.mail = append(m.mail, k)
	m.events = append(m.events, orgevent.Event{
		ID: "mail:" + k.ID, Kind: orgevent.MailSent, Who: sender, WhoName: "Admin", Detail: subject, At: k.SentAt,
	})
	return k, nil
}

func (m *memoryOrgEvents) MailOf(ctx context.Context, user grn.GRN, of orgevent.From, f listfilter.Filter) ([]orgevent.Mail, error) {
	if of.Org.IsZero() && m.outside != nil {
		if err := m.outside(ctx); err != nil {
			return nil, err
		}
	}
	if err := m.downIn[of.Org]; err != nil {
		return nil, err
	}
	var out []orgevent.Mail
	for i := len(m.mail) - 1; i >= 0; i-- {
		k := m.mail[i]
		if !of.Org.IsZero() && k.Org != of.Org || slices.Contains(of.Except, k.Org) {
			continue
		}
		for _, u := range m.orgs.members[k.Org] {
			if u == user && olderThan(k.SentAt, k.ID, f.After) && len(out) < f.Limit {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

type orgEventFixture struct {
	*registrationFixture
	store *memoryOrgEvents
}

func newOrgEventFixture(t *testing.T) *orgEventFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	o := orgGRNOf(f.slug)
	store := &memoryOrgEvents{
		orgs: &memoryOrgs{members: map[grn.GRN][]grn.GRN{o: {userGRNOf("admin-sub"), userGRNOf("member-sub"), userGRNOf("reader-sub")}}},
	}
	f.server.WithOrgEvents(store)
	for _, a := range []string{org.ActionOrgEventRead, org.ActionOrgMailSend} {
		f.allowed[permission{userGRNOf("admin-sub"), a}] = true
	}
	return &orgEventFixture{registrationFixture: f, store: store}
}

func TestOrgEvents_AnAdministratorReadsThemNewestFirstWithALimit(t *testing.T) {
	f := newOrgEventFixture(t)
	now := time.Now().UTC()
	for i, kind := range []orgevent.Kind{orgevent.MemberJoined, orgevent.InvitationAccepted, orgevent.BotRegistered, orgevent.BotEnded} {
		f.store.events = append(f.store.events, orgevent.Event{
			ID: "e" + strconv.Itoa(i), Kind: kind, Who: userGRNOf("member-sub"), WhoName: "Member", Detail: "member",
			At: now.Add(-time.Duration(10-i) * time.Minute),
		})
	}

	rec := f.do(t, "GET", f.path("/events"), "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.OrgEventList](t, rec).Events
	require.Len(t, got, 4)
	assert.Equal(t, apigen.BotEnded, got[0].Kind, "newest first")
	assert.Equal(t, apigen.MemberJoined, got[3].Kind)
	assert.Equal(t, userGRNOf("member-sub").String(), got[0].Who)

	limited := decodeBody[apigen.OrgEventList](t, f.do(t, "GET", f.path("/events?pageSize=2"), "", f.admin))
	require.Len(t, limited.Events, 2)
	require.NotNil(t, limited.NextPageToken)
	older := decodeBody[apigen.OrgEventList](t, f.do(t, "GET",
		f.path("/events?pageSize=2&pageToken="+*limited.NextPageToken), "", f.admin))
	assert.Equal(t, []string{"e1", "e0"}, []string{older.Events[0].Id, older.Events[1].Id}, "an older page follows the token")
	assert.Nil(t, older.NextPageToken, "the oldest page is the last")
	assert.Len(t, decodeBody[apigen.OrgEventList](t, f.do(t, "GET", f.path("/events?pageSize=101"), "", f.admin)).Events, 4,
		"a size past the bound is the bound")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", f.path("/events?pageToken=nonsense"), "", f.admin).Code)
}

// TestOrgEvents_OnlyAnAdministratorReadsThemOrSendsMail holds the refusal
// of #2839: the organization's server decides, a member and a stranger
// are turned away, and a refusal changes nothing.
func TestOrgEvents_OnlyAnAdministratorReadsThemOrSendsMail(t *testing.T) {
	f := newOrgEventFixture(t)
	for name, cookie := range map[string]*http.Cookie{"a member": f.member, "another member": f.reader, "a stranger": f.nobody} {
		assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/events"), "", cookie).Code, "%s reads no events", name)
		assert.Equal(t, http.StatusForbidden,
			f.do(t, "POST", f.path("/mail"), `{"subject":"hi","body":"all"}`, cookie).Code, "%s sends no mail", name)
	}
	assert.Empty(t, f.store.mail, "a refused send keeps nothing")
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.path("/events"), "").Code)
}

func TestOrgMail_AnAdministratorMailsEveryMemberAndEachReadsIt(t *testing.T) {
	f := newOrgEventFixture(t)

	rec := f.do(t, "POST", f.path("/mail"), `{"subject":"  Freeze  ","body":"Nothing ships on Friday.\nThanks."}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	sent := decodeBody[apigen.OrgMailSent](t, rec)
	assert.Equal(t, "Freeze", sent.Subject, "the subject is trimmed")
	assert.Equal(t, 3, sent.Recipients, "the administrator and both members")

	for name, cookie := range map[string]*http.Cookie{"admin": f.admin, "member": f.member, "reader": f.reader} {
		rec := f.do(t, "GET", "/me/org-mail", "", cookie)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		mail := decodeBody[apigen.OrgMailList](t, rec).Mail
		require.Len(t, mail, 1, name)
		assert.Equal(t, "Nothing ships on Friday.\nThanks.", mail[0].Body, name)
		assert.Equal(t, userGRNOf("admin-sub").String(), mail[0].Sender, "the sender is the caller")
	}
	assert.Empty(t, decodeBody[apigen.OrgMailList](t, f.do(t, "GET", "/me/org-mail", "", f.nobody)).Mail, "a stranger reads none")

	events := decodeBody[apigen.OrgEventList](t, f.do(t, "GET", f.path("/events"), "", f.admin)).Events
	require.Len(t, events, 1)
	assert.Equal(t, apigen.MailSent, events[0].Kind)
	assert.Equal(t, "Freeze", events[0].Detail)
}

func TestOrgMail_RefusesWhatCannotBeSent(t *testing.T) {
	f := newOrgEventFixture(t)
	long := make([]byte, orgevent.MaxBodyBytes+1)
	for i := range long {
		long[i] = 'a'
	}
	for name, body := range map[string]string{
		"no subject":       `{"subject":"","body":"x"}`,
		"blank subject":    `{"subject":"   ","body":"x"}`,
		"no body":          `{"subject":"s","body":""}`,
		"blank body":       `{"subject":"s","body":" \n "}`,
		"a long body":      `{"subject":"s","body":"` + string(long) + `"}`,
		"a control mark":   `{"subject":"s","body":"a\u0000b"}`,
		"a broken subject": `{"subject":"a\nb","body":"x"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/mail"), body, f.admin).Code, name)
	}
	assert.Empty(t, f.store.mail)
}

// TestOrgAccess_AnAdministratorReadsEveryRegistrationInOneCall holds
// #2850: the entries of all of the organization's registered bots come
// in one read, with each bot's name, newest first and limited, and only
// an administrator reads them.
func TestOrgAccess_AnAdministratorReadsEveryRegistrationInOneCall(t *testing.T) {
	f := newRegistrationFixture(t)
	names := []string{"Reviewer", "Planner", "Writer"}
	var tokens []string
	var bots []apigen.RegisteredBot
	for _, n := range names {
		bot := f.request(t, `{"name":"`+n+`","soul":"Does the work.","isolation":"on_this_pc"}`)
		require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
		rec := f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		tokens = append(tokens, decodeBody[apigen.RegisteredBotCredential](t, rec).Token)
		bots = append(bots, bot)
	}
	for i, bot := range bots {
		at := time.Now().UTC().Add(-time.Duration(10-i) * time.Minute).Format(time.RFC3339)
		require.Equal(t, http.StatusCreated, f.bearerDo(t, "POST", f.botPath(bot, "/access"),
			`{"actor":"owner","target":"mailbox","openedAt":"`+at+`"}`, tokens[i]).Code)
	}

	rec := f.do(t, "GET", f.path("/registered-bot-access"), "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.OrgBotAccessList](t, rec).Entries
	require.Len(t, got, 3)
	assert.Equal(t, []string{"Writer", "Planner", "Reviewer"}, []string{got[0].BotName, got[1].BotName, got[2].BotName}, "newest first, each with its bot's name")
	assert.Equal(t, bots[2].Grn, got[0].Bot)

	limited := decodeBody[apigen.OrgBotAccessList](t, f.do(t, "GET", f.path("/registered-bot-access?pageSize=2"), "", f.admin))
	assert.Len(t, limited.Entries, 2)
	require.NotNil(t, limited.NextPageToken)
	older := decodeBody[apigen.OrgBotAccessList](t, f.do(t, "GET",
		f.path("/registered-bot-access?pageSize=2&pageToken="+*limited.NextPageToken), "", f.admin)).Entries
	require.Len(t, older, 1)
	assert.Equal(t, "Reviewer", older[0].BotName)

	for name, cookie := range map[string]*http.Cookie{"the owner": f.member, "another member": f.reader, "a stranger": f.nobody} {
		assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/registered-bot-access"), "", cookie).Code, name)
	}
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.path("/registered-bot-access"), "").Code)
}

// TestOrgEvents_EntriesOfOneInstantAreNeitherSkippedNorRepeatedBetweenPages
// holds the page cursor: it is the (time, id) of the oldest entry held, so
// events stamped with the same instant fall on one page or the next.
func TestOrgEvents_EntriesOfOneInstantAreNeitherSkippedNorRepeatedBetweenPages(t *testing.T) {
	f := newOrgEventFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	for _, id := range []string{"e1", "e2", "e3", "e4", "e5"} {
		f.store.events = append(f.store.events, orgevent.Event{
			ID: id, Kind: orgevent.MemberJoined, Who: userGRNOf("member-sub"), WhoName: "Member", Detail: "member", At: at,
		})
	}

	var seen []string
	query := "?pageSize=2"
	for range 5 {
		page := decodeBody[apigen.OrgEventList](t, f.do(t, "GET", f.path("/events"+query), "", f.admin))
		for _, e := range page.Events {
			seen = append(seen, e.Id)
		}
		if page.NextPageToken == nil {
			break
		}
		query = "?pageSize=2&pageToken=" + *page.NextPageToken
	}
	assert.Equal(t, []string{"e5", "e4", "e3", "e2", "e1"}, seen, "each once, newest id first")
}

// TestOrgEvents_AMemberOfAnotherOrganizationReadsNothingOfThisOne holds
// the per-organization check: holding the actions in one's own organization
// opens none of another's events, mail or bots' access log.
func TestOrgEvents_AMemberOfAnotherOrganizationReadsNothingOfThisOne(t *testing.T) {
	f := newOrgEventFixture(t)
	f.store.events = append(f.store.events, orgevent.Event{
		ID: "e0", Kind: orgevent.MemberJoined, Who: userGRNOf("member-sub"), WhoName: "Member", Detail: "member", At: time.Now().UTC().Add(-time.Hour),
	})
	outsider := f.sessionCookieFor(t, "outsider-sub", "Outsider")
	createOrg(t, f.fixture, outsider, "beta")
	for _, a := range []string{org.ActionOrgEventRead, org.ActionOrgMailSend, org.ActionBotRegister} {
		f.allowed[permission{userGRNOf("outsider-sub"), a}] = true
	}

	require.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/events"), "", f.admin).Code, "the organization's own administrator reads it")
	for _, c := range []struct{ method, path, body string }{
		{"GET", f.path("/events"), ""},
		{"POST", f.path("/mail"), `{"subject":"hi","body":"all"}`},
		{"GET", f.path("/registered-bot-access"), ""},
	} {
		rec := f.do(t, c.method, c.path, c.body, outsider)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code, "%s %s", c.method, c.path)
		assert.NotContains(t, rec.Body.String(), "e0", "%s %s shows nothing of the organization", c.method, c.path)
	}
	assert.Empty(t, f.store.mail, "a refused send keeps nothing")
}

// TestOrgEvents_AMemberWithoutTheActionIsRefused holds that membership
// alone reads no events and sends no mail: each action is its own.
func TestOrgEvents_AMemberWithoutTheActionIsRefused(t *testing.T) {
	f := newOrgEventFixture(t)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionOrgEventRead}] = true

	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/events"), "", f.member).Code, "the read is granted")
	assert.Equal(t, http.StatusForbidden,
		f.do(t, "POST", f.path("/mail"), `{"subject":"hi","body":"all"}`, f.member).Code, "but the send is not")
	assert.Empty(t, f.store.mail)

	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionOrgEventRead})
	f.allowed[permission{userGRNOf("member-sub"), org.ActionOrgMailSend}] = true
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/events"), "", f.member).Code, "the send does not read")
}
