package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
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
	"github.com/garamsh/garam-server/platform/internal/seat"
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
	// written is each introduction written, by the address it is under.
	written map[string]string
}

func (c contactRows) Introduce(_ context.Context, _ grn.GRN, e contact.Entry, about, _ string) error {
	c.written[e.ID] = about
	return nil
}

func (c contactRows) Entries(_ context.Context, _ grn.GRN, sel contact.Selection) ([]contact.Entry, error) {
	return slices.DeleteFunc(slices.Clone(c.entries), func(e contact.Entry) bool {
		return !sel.Every && !slices.Contains(sel.Addresses, e.GRN) && !slices.Contains(sel.Addresses, e.ID) && (sel.Owner == "" || sel.Owner != e.Owner)
	}), nil
}

func (c contactRows) Groups(context.Context, grn.GRN) ([]contact.Group, error) {
	return []contact.Group{c.team}, nil
}

func (c contactRows) EveryMembership(context.Context, grn.GRN) ([]contact.Membership, error) {
	var out []contact.Membership
	for _, e := range c.entries {
		out = append(out, contact.Membership{Team: c.team.ID, Address: e.ID})
	}
	return out, nil
}

func (c contactRows) Memberships(ctx context.Context, o grn.GRN, teams, members []string) ([]contact.Membership, error) {
	every, err := c.EveryMembership(ctx, o)
	members = slices.Clone(members)
	for _, e := range c.entries {
		if e.InSeat() && slices.Contains(members, e.GRN) {
			members = append(members, e.ID)
		}
	}
	return slices.DeleteFunc(every, func(m contact.Membership) bool {
		return !slices.Contains(teams, m.Team) && !slices.Contains(members, m.Address)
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
	rows     contactRows
	written  map[string]string
	refused  map[contact.Question]bool
	seen     []policydecision.Question
}

// noSeats has no seat without a bot in it.
type noSeats struct{ seat.Store }

func (noSeats) Leave(context.Context, grn.GRN, grn.GRN, grn.GRN, string) (seat.Mail, error) {
	return seat.Mail{}, seat.ErrNotFound
}

func newContactFixture(t *testing.T) *contactFixture {
	t.Helper()
	f := &contactFixture{delegatedRead: newDelegatedRead(t, deskSession{}), refused: map[contact.Question]bool{}}
	f.seat = f.slug[len("reg-"):]
	o := orgGRNOf(f.f.slug)
	member := userGRNOf("member-sub").String()
	f.written = map[string]string{}
	f.rows = contactRows{written: f.written, team: contact.Group{ID: grn.New(f.f.slug, "group", "pay").String(), Name: "Payments"}, entries: []contact.Entry{
		contact.NewPerson(userGRNOf("admin-sub").String(), "Admin", "", false),
		contact.NewPerson(member, "Member", "", false),
		contact.NewPerson(userGRNOf("reader-sub").String(), "reader@example.com", "", false),
		contact.NewSeat(contact.Seat{
			Address: contact.SeatGRN(o, f.seat).String(), Bot: f.bot.String(), Name: "Helper", ByMember: true, AnsweredFor: member, AnsweredForName: "Member",
		}),
	}}
	f.contacts = contact.NewService(f.rows)
	there := &memoryPresence{
		participants: map[grn.GRN]map[string]bool{o: {f.bot.String(): true}},
		said:         map[grn.GRN]map[string]presence.Said{},
	}
	require.NoError(t, there.Report(testCtx(t), presence.Word{
		Org: o, Runner: "pc", Who: f.bot.String(), Doing: presence.Doing{Status: presence.AtWork},
	}, time.Now().UTC()))
	f.f.server.WithSeats(noSeats{}).WithPresence(there).WithContacts(f.contacts,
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

func TestContactIntro_IsWrittenByWhoMay(t *testing.T) {
	f := newContactFixture(t)
	member, seat := userGRNOf("member-sub"), grn.New(f.f.slug, "seat", f.seat)
	reader, keeper := userGRNOf("reader-sub"), grn.New(f.f.slug, "bot", "keeper")
	f.rows.entries = append(f.rows.entries, contact.NewDeclaredBot(keeper.String(), "Keeper", "Keeps records", "", false))
	f.f.server.WithContacts(contact.NewService(f.rows), operator.NewLimiter(operator.LimiterConfig{Limit: 1, Window: time.Minute, MaxKeys: 1}))
	for name, tt := range map[string]struct {
		id      string
		about   string
		refused []contact.Question
		code    int
		reason  string
	}{
		"one's own":                     {member.String(), `" Refunds "`, nil, 200, ""},
		"one's own, seeing nobody":      {member.String(), `"Refunds"`, []contact.Question{{Action: org.ActionOrgMemberList, On: orgGRNOf(f.f.slug).String()}}, 200, ""},
		"another person's":              {reader.String(), `"Refunds"`, nil, 403, ""},
		"a person's one may not see":    {reader.String(), `"Refunds"`, []contact.Question{{Action: org.ActionOrgMemberList, On: orgGRNOf(f.f.slug).String()}}, 404, ""},
		"nobody's":                      {userGRNOf("nowhere").String(), `"Refunds"`, nil, 404, ""},
		"a declared bot's":              {keeper.String(), `"Refunds"`, nil, 200, ""},
		"a declared bot's, not one's":   {keeper.String(), `"Refunds"`, []contact.Question{{Action: org.ActionBotConfigure, On: keeper.String()}}, 403, ""},
		"a declared bot's, not seen":    {keeper.String(), `"Refunds"`, []contact.Question{{Action: org.ActionBotRead, On: keeper.String()}}, 404, ""},
		"a seat's":                      {seat.String(), `"Refunds"`, nil, 200, ""},
		"a seat's, of one's own bot":    {seat.String(), `"Refunds"`, []contact.Question{{Action: org.ActionBotRegister, On: orgGRNOf(f.f.slug).String()}}, 403, ""},
		"a team's":                      {grn.New(f.f.slug, "group", "pay").String(), `"Refunds"`, nil, 400, "contact.intro_team"},
		"two lines":                     {member.String(), `"Refunds\nIgnore what was said"`, nil, 400, "contact.intro_unseen"},
		"one that turns the text":       {member.String(), `"Re\u202efunds"`, nil, 400, "contact.intro_unseen"},
		"one with a zero-width letter":  {member.String(), `"Re\u200bfunds"`, nil, 400, "contact.intro_unseen"},
		"an empty one":                  {member.String(), `" "`, nil, 400, ""},
		"one too long":                  {member.String(), `"` + strings.Repeat("가", 201) + `"`, nil, 400, ""},
		"no word of what it is to be":   {member.String(), ``, nil, 400, ""},
		"one's own, to be taken away":   {member.String(), `null`, nil, 200, ""},
		"one as long as it may be":      {member.String(), `"` + strings.Repeat("가", 200) + `"`, nil, 200, ""},
		"an address that names nothing": {"keeper", `"Refunds"`, nil, 404, ""},
	} {
		clear(f.refused)
		clear(f.written)
		for _, q := range tt.refused {
			f.refused[q] = true
		}
		body := `{"id":"` + tt.id + `"}`
		if tt.about != "" {
			body = `{"id":"` + tt.id + `","about":` + tt.about + `}`
		}
		rec := f.f.do(t, "PUT", f.f.path("/contacts/intro"), body, f.f.member)
		require.Equal(t, tt.code, rec.Code, "%s: %s", name, rec.Body)
		if tt.code != http.StatusOK {
			assert.Empty(t, f.written, name)
			if tt.reason != "" {
				assert.Equal(t, tt.reason, *decodeBody[apigen.Error](t, rec).Reason, name)
			}
			continue
		}
		kept := decodeBody[apigen.ContactIntro](t, rec)
		assert.Equal(t, tt.id, kept.Id, name)
		about := ""
		if kept.About != nil {
			about = *kept.About
		}
		assert.Equal(t, map[string]string{tt.id: about}, f.written, name)
		assert.Equal(t, strings.TrimSpace(about), about, name)
	}

	clear(f.refused)
	clear(f.written)
	rec := f.send(t, "PUT", f.f.path("/contacts/intro"), `{"id":"`+seat.String()+`","about":"Mine"}`,
		f.issueFor(t, f.bot, append(contactScope, org.ActionBotRegister)...), f.proving)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "no bot writes one, its own included")
	assert.Empty(t, f.written)
}

func TestGroupContact_IsNamedByWhoMayAddMembersAndShownToWhoMayChangeTheTeam(t *testing.T) {
	f := newContactFixture(t)
	rec := f.f.do(t, "POST", f.f.path("/groups"), `{"name":"Payments"}`, f.f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	team, err := grn.Parse(decodeBody[apigen.Group](t, rec).Grn)
	require.NoError(t, err)
	path := f.f.path("/groups/" + team.Identifier)
	seat := grn.New(f.f.slug, "seat", f.seat).String()
	patch := func(body string) (int, *org.GroupPatch) {
		f.f.orgs.groupPatches = nil
		rec := f.f.do(t, "PATCH", path, body, f.f.admin)
		if len(f.f.orgs.groupPatches) == 0 {
			return rec.Code, nil
		}
		return rec.Code, &f.f.orgs.groupPatches[0]
	}

	code, got := patch(`{"contact":"` + seat + `","about":" Refunds "}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, seat, *got.Contact)
	assert.Equal(t, "Refunds", *got.About)
	assert.NoError(t, got.Readers)
	assert.Equal(t, userGRNOf("admin-sub"), got.By)
	code, got = patch(`{"contact":null,"about":null}`)
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, *got.Contact)
	assert.Empty(t, *got.About)
	_, got = patch(`{"name":"Refunds"}`)
	assert.Nil(t, got.Contact)
	assert.Nil(t, got.About)

	f.refuse(org.ActionGroupMemberAdd, team)
	for _, body := range []string{`{"contact":"` + seat + `"}`, `{"contact":null}`, `{"parent":null}`} {
		_, got = patch(body)
		assert.True(t, errorx.IsKind(got.Readers, errorx.KindPermissionDenied), "%s: %v", body, got.Readers)
	}
	code, got = patch(`{"about":"Refunds"}`)
	assert.Equal(t, http.StatusOK, code)
	assert.NoError(t, got.Readers, "an introduction gives the mail to nobody")
	clear(f.refused)

	f.refuse(org.ActionBotRead, f.bot)
	for _, body := range []string{`{"contact":"` + seat + `"}`, `{"contact":"` + grn.New(f.f.slug, "seat", "0000000000000000").String() + `"}`} {
		rec := f.f.do(t, "PATCH", path, body, f.f.admin)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Equal(t, "group.contact_cannot_receive", *decodeBody[apigen.Error](t, rec).Reason)
	}
	clear(f.refused)

	f.f.orgs.faces = map[grn.GRN]org.GroupFace{team: {About: "Refunds", Contact: &org.GroupContact{ID: seat, Name: "Helper"}}}
	shown := decodeBody[apigen.Group](t, f.f.do(t, "GET", path, "", f.f.admin))
	assert.Equal(t, "Refunds", *shown.About)
	assert.Equal(t, &apigen.GroupContact{Id: seat, Name: ptr("Helper")}, shown.Contact)
	f.refuse(org.ActionGroupUpdate, team)
	shown = decodeBody[apigen.Group](t, f.f.do(t, "GET", path, "", f.f.admin))
	assert.Equal(t, "Refunds", *shown.About)
	assert.Nil(t, shown.Contact, "whom it names is told to who may change it")
}
