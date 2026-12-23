package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/wire"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// contactScope is what the connectors ask a bot's token for.
var contactScope = []string{
	org.ActionOrgMemberList, org.ActionBotRead, org.ActionGroupRead, org.ActionGroupMemberList,
	message.ActionSend, org.ActionPresenceRead,
}

// contactRows are the rows of one organization with one team, whose
// members are everybody there.
type contactRows struct {
	contact.Store
	entries []contact.Entry
	team    contact.Group
}

func (c contactRows) Entries(_ context.Context, _ grn.GRN, sel contact.Selection) ([]contact.Entry, error) {
	return slices.DeleteFunc(slices.Clone(c.entries), func(e contact.Entry) bool {
		return !sel.Every && !slices.Contains(sel.GRNs, e.GRN) && (sel.Owner == "" || sel.Owner != e.Owner)
	}), nil
}

func (c contactRows) Groups(context.Context, grn.GRN) ([]contact.Group, error) {
	return []contact.Group{c.team}, nil
}

func (c contactRows) EveryMembership(context.Context, grn.GRN) ([]contact.Membership, error) {
	var out []contact.Membership
	for _, e := range c.entries {
		out = append(out, contact.Membership{Team: c.team.ID, Member: e.GRN})
	}
	return out, nil
}

func (c contactRows) Memberships(ctx context.Context, o grn.GRN, teams, members []string) ([]contact.Membership, error) {
	every, err := c.EveryMembership(ctx, o)
	return slices.DeleteFunc(every, func(m contact.Membership) bool {
		return !slices.Contains(teams, m.Team) && !slices.Contains(members, m.Member)
	}), err
}

func (contactRows) Exchanged(context.Context, grn.GRN, string, time.Time) (map[string]time.Time, error) {
	return nil, nil
}

// contactFixture has a member's bot, which is at work, and three people
// of its team, one of whom signed in with an email address as a name.
type contactFixture struct {
	delegatedRead
	seat     string
	contacts *contact.Service
	refused  map[contact.Question]bool
	seen     []policydecision.Question
}

func newContactFixture(t *testing.T) *contactFixture {
	t.Helper()
	f := &contactFixture{delegatedRead: newDelegatedRead(t, deskSession{}), refused: map[contact.Question]bool{}}
	f.seat = f.slug[len("reg-"):]
	o := orgGRNOf(f.f.slug)
	member := userGRNOf("member-sub").String()
	rows := contactRows{team: contact.Group{ID: grn.New(f.f.slug, "group", "pay").String(), Name: "Payments"}, entries: []contact.Entry{
		contact.NewPerson(userGRNOf("admin-sub").String(), "Admin", false),
		contact.NewPerson(member, "Member", false),
		contact.NewPerson(userGRNOf("reader-sub").String(), "reader@example.com", false),
		contact.NewMembersBot(f.bot, "Helper", member, "Member", false),
	}}
	f.contacts = contact.NewService(rows)
	there := &memoryPresence{
		participants: map[grn.GRN]map[string]bool{o: {f.bot.String(): true}},
		said:         map[grn.GRN]map[string]presence.Said{},
	}
	require.NoError(t, there.Report(testCtx(t), presence.Word{
		Org: o, Runner: "pc", Who: f.bot.String(), Doing: presence.Doing{Status: presence.AtWork},
	}, time.Now().UTC()))
	f.f.server.WithPresence(there).WithContacts(f.contacts,
		operator.NewLimiter(operator.LimiterConfig{Limit: 3, Window: time.Minute, MaxKeys: 10}))
	clear(f.f.allowed)
	f.f.probe = func(q policydecision.Question) bool {
		f.seen = append(f.seen, q)
		return !f.refused[contact.Question{Action: q.Action, On: q.Resource.String()}]
	}
	f.f.grants = func(q policydecision.Question) bool {
		return !f.refused[contact.Question{Action: q.Action, On: q.Resource.String()}]
	}
	return f
}

func (f *contactFixture) refuse(action string, on grn.GRN) {
	f.refused[contact.Question{Action: action, On: on.String()}] = true
}

func (f *contactFixture) asBot(t *testing.T, path string, scope ...string) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodGet, f.f.path(path), "", f.issueFor(t, f.bot, scope...), f.proving)
}

func find(contacts []apigen.Contact, id string) *apigen.Contact {
	for i := range contacts {
		if contacts[i].Id == id {
			return &contacts[i]
		}
	}
	return nil
}

func TestContacts_AMembersListSaysWhoIsWho(t *testing.T) {
	f := newContactFixture(t)
	rec := f.f.do(t, "GET", f.f.path("/contacts?states=working"), "", f.f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "@", "no email address is answered as a name")
	list := decodeBody[apigen.ContactList](t, rec)
	require.Len(t, list.Own, 3)
	assert.Nil(t, list.Kept)

	seat := grn.New(f.f.slug, "seat", f.seat).String()
	helper := find(list.Own, seat)
	require.NotNil(t, helper, "a member's bot is at its seat: %s", rec.Body)
	assert.Equal(t, apigen.ContactBot, helper.Kind)
	assert.Equal(t, f.bot.String(), helper.FilledBy.Id)
	assert.Equal(t, userGRNOf("member-sub").String(), helper.AnswersFor.Id)
	assert.Equal(t, "Payments", helper.Teams[0].Name)
	assert.Equal(t, apigen.PresenceState(presence.AtWork), *helper.Presence)
	assert.Equal(t, []apigen.ContactAccepts{apigen.ContactAcceptsMail}, helper.Accepts)
	assert.Nil(t, find(list.Own, userGRNOf("reader-sub").String()).Name)

	rec = f.f.do(t, "GET", f.f.path("/contacts"), "", f.f.member)
	assert.Equal(t, apigen.PresenceState(presence.Online), *find(decodeBody[apigen.ContactList](t, rec).Own, seat).Presence,
		"a client of before knows no bot at work")

	f.refuse(org.ActionPresenceRead, orgGRNOf(f.f.slug))
	rec = f.f.do(t, "GET", f.f.path("/contacts?states=working"), "", f.f.member)
	helper = find(decodeBody[apigen.ContactList](t, rec).Own, seat)
	require.NotNil(t, helper)
	assert.Nil(t, helper.Presence, "and nothing else is left out")
}

func TestContacts_ABotIsAskedTogetherWithItsOwner(t *testing.T) {
	f := newContactFixture(t)
	rec := f.asBot(t, "/contacts", contactScope...)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.ContactList](t, rec).Own, 3)
	require.NotEmpty(t, f.seen)
	for _, q := range f.seen {
		assert.Equal(t, userGRNOf("member-sub"), q.Subject)
		assert.Equal(t, f.bot, q.Actor)
		assert.True(t, q.Probe, "what is left out is no refused attempt")
	}
}

func TestContacts_ATokenIsHeldToWhatItCarries(t *testing.T) {
	f := newContactFixture(t)
	for _, path := range []string{"/contacts", "/contacts/search?q=Admin", "/contacts/lookup?id=" + f.bot.String()} {
		for _, missing := range contactScope {
			f.seen = nil
			f.f.server.WithContacts(contact.NewService(contactRows{}), operator.NewLimiter(operator.LimiterConfig{Limit: 9, Window: time.Minute, MaxKeys: 1}))
			rec := f.asBot(t, path, slices.DeleteFunc(slices.Clone(contactScope), func(a string) bool { return a == missing })...)
			if missing != org.ActionPresenceRead {
				assert.Equal(t, http.StatusForbidden, rec.Code, "%s without %s", path, missing)
				assert.True(t, refusedForScope(rec.Body.Bytes()), rec.Body.String())
				continue
			}
			assert.Equal(t, http.StatusOK, rec.Code, "%s without %s: %s", path, missing, rec.Body)
			for _, q := range f.seen {
				assert.NotEqual(t, missing, q.Action, "what the token does not carry is not asked for it")
			}
		}
	}
}

func TestContacts_WithoutADecisionAnswersNothing(t *testing.T) {
	f := newContactFixture(t)
	paths := []string{
		"/contacts", "/contacts/search?q=Admin", "/contacts/lookup?id=" + f.bot.String(),
		"/contacts/search?team=" + url.QueryEscape(grn.New(f.f.slug, "group", "pay").String()),
		"/contacts/search?team=" + url.QueryEscape(grn.New(f.f.slug, "group", "nowhere").String()),
	}
	f.f.server.WithContacts(f.contacts, operator.NewLimiter(operator.LimiterConfig{Limit: 9, Window: time.Minute, MaxKeys: 10}))
	f.f.fault = errorx.New(errorx.KindUnavailable, "the policy service is away")
	for _, path := range paths {
		rec := f.f.do(t, "GET", f.f.path(path), "", f.f.member)
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "%s: %s", path, rec.Body)
	}
	f.f.fault = policydecision.ErrActorNotSubjects
	for _, path := range paths {
		rec := f.asBot(t, path, contactScope...)
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "a bot the service has not heard of: %s: %s", path, rec.Body)
	}
}

// TestSeatMail_BothQuestionsAreAskedAtOnce has what is refused, and a
// bot that is not there, asked about alike.
func TestSeatMail_BothQuestionsAreAskedAtOnce(t *testing.T) {
	f := newContactFixture(t)
	other := grn.New(f.f.slug, "bot", "reg-0000000000000001")
	token := f.issueFor(t, f.bot, message.ActionSend)
	for name, refused := range map[string][]string{
		"to be read": {org.ActionBotRead}, "to be sent to": {message.ActionSend}, "for either": {org.ActionBotRead, message.ActionSend},
	} {
		clear(f.refused)
		for _, action := range refused {
			f.refuse(action, other)
		}
		var asked []string
		grants := f.f.grants
		f.f.grants = func(q policydecision.Question) bool {
			if q.Resource == other {
				asked = append(asked, q.Action)
			}
			return grants(q)
		}
		before := f.f.batches.Load()
		rec := f.send(t, "POST", f.f.path("/registered-bots/"+other.Identifier+"/mail"), `{"body":"hi"}`, token, f.proving)
		f.f.grants = grants
		assert.Equal(t, http.StatusNotFound, rec.Code, "not %s: %s", name, rec.Body)
		assert.ElementsMatch(t, []string{org.ActionBotRead, message.ActionSend}, asked, "not %s", name)
		assert.Equal(t, before+1, f.f.batches.Load(), "not %s", name)
	}
}

func TestContacts_RefusesWhatItCannotAnswer(t *testing.T) {
	f := newContactFixture(t)
	get := func(path string, cookie *http.Cookie) (int, string) {
		rec := f.f.do(t, "GET", f.f.path(path), "", cookie)
		var refusal apigen.Error
		if rec.Code != http.StatusOK {
			refusal = decodeBody[apigen.Error](t, rec)
		}
		if refusal.Reason == nil {
			return rec.Code, ""
		}
		return rec.Code, *refusal.Reason
	}
	for _, path := range []string{"/contacts", "/contacts/search?q=a", "/contacts/lookup?id=a"} {
		code, _ := get(path, f.f.nobody)
		assert.Equal(t, http.StatusForbidden, code, "one who is not of the organization: %s", path)
	}
	for _, path := range []string{"/contacts?states=away", "/contacts/search?q=a&limit=0", "/contacts/search?q=a&kind=robot"} {
		code, _ := get(path, f.f.member)
		assert.Equal(t, http.StatusBadRequest, code, path)
	}
	code, reason := get("/contacts/search", f.f.member)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "contact.nothing_asked", reason)
	code, _ = get("/contacts/search?team="+url.QueryEscape("grn:acme/iam/group/nowhere"), f.f.member)
	assert.Equal(t, http.StatusNotFound, code)
}

func TestContacts_OneCallerSearchesSoOften(t *testing.T) {
	f := newContactFixture(t)
	search := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		return f.f.do(t, "GET", f.f.path("/contacts/search?q=Admin"), "", cookie)
	}
	for range 3 {
		require.Equal(t, http.StatusOK, search(f.f.member).Code)
	}
	rec := search(f.f.member)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
	assert.Equal(t, http.StatusOK, search(f.f.reader).Code, "another is not held up")
}

func TestSeatMail_IsTheMailOfTheBotInTheSeat(t *testing.T) {
	f := newContactFixture(t)
	seat := f.f.path("/seats/" + f.seat + "/mail")
	rec := f.f.do(t, "POST", seat, `{"body":"hi"}`, f.f.reader)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	sent := decodeBody[apigen.SeatMail](t, rec)
	assert.Equal(t, grn.New(f.f.slug, "seat", f.seat).String(), sent.Seat)
	assert.Equal(t, f.bot.String(), *sent.Bot)
	assert.False(t, sent.Waiting)

	mail := f.asBot(t, "/registered-bots/"+f.slug+"/mail", message.ActionSend)
	require.Equal(t, http.StatusOK, mail.Code, mail.Body.String())
	waiting := decodeBody[apigen.BotMailList](t, mail).Mail
	require.Len(t, waiting, 1)
	assert.Equal(t, sent.Id, waiting[0].Id)

	own := f.send(t, "POST", seat, `{"body":"hi"}`, f.issueFor(t, f.bot, message.ActionSend), f.proving)
	assert.Equal(t, http.StatusBadRequest, own.Code)
	assert.Equal(t, "message.self", *decodeBody[apigen.Error](t, own).Reason)
}

// TestSeatMail_ASeatOneMayNotWriteToIsNotThere holds ADR-0409 decision
// 3: the two refusals are one, and 403 is of the caller alone.
func TestSeatMail_ASeatOneMayNotWriteToIsNotThere(t *testing.T) {
	f := newContactFixture(t)
	seat := f.f.path("/seats/" + f.seat + "/mail")
	missing := f.f.do(t, "POST", f.f.path("/seats/0000000000000000/mail"), `{"body":"hi"}`, f.f.reader)
	require.Equal(t, http.StatusNotFound, missing.Code)

	assert.Equal(t, http.StatusForbidden, f.f.do(t, "POST", seat, `{"body":"hi"}`, f.f.nobody).Code)
	assert.Equal(t, http.StatusForbidden,
		f.send(t, "POST", seat, `{"body":"hi"}`, f.issueFor(t, f.bot, org.ActionBotRead), f.proving).Code)

	f.refuse(org.ActionBotRead, f.bot)
	refused := f.f.do(t, "POST", seat, `{"body":"hi"}`, f.f.reader)
	assert.Equal(t, http.StatusNotFound, refused.Code)
	assert.JSONEq(t, missing.Body.String(), refused.Body.String())
	assert.Empty(t, f.f.store.mail)
}

// TestSeat_IsNobodyToGiveMembershipOrPoliciesTo has a seat's address
// named where somebody or something is.
func TestSeat_IsNobodyToGiveMembershipOrPoliciesTo(t *testing.T) {
	f := newContactFixture(t)
	made := func(kind string) string {
		rec := f.f.do(t, "POST", f.f.path("/"+kind), `{"name":"Payments"}`, f.f.admin)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		g, err := grn.Parse(decodeBody[struct{ Grn string }](t, rec).Grn)
		require.NoError(t, err)
		return g.Identifier
	}
	seat := grn.New(f.f.slug, "seat", f.seat).String()
	for path, body := range map[string]string{
		"/groups/" + made("groups") + "/members":     `{"memberGrn":"` + seat + `"}`,
		"/projects/" + made("projects") + "/members": `{"memberGrn":"` + seat + `"}`,
	} {
		rec := f.f.do(t, "POST", f.f.path(path), body, f.f.admin)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", path, rec.Body)
		assert.Contains(t, rec.Body.String(), wire.MessageOf(contact.ErrSeat))
	}
}
