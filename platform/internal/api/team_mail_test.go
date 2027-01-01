package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam/lib/grn"
)

// teamRows keeps the mail of one organization's teams in memory.
type teamRows struct {
	chart   teammail.Chart
	pieces  []teammail.Piece
	answers []teammail.Answer
	taken   map[string]bool
	// seated are the seats bots are in, by bot.
	seated map[string]string
	// answered, where set, runs once an answer is stored.
	answered func()
}

func (m *teamRows) at(n int) (string, time.Time) {
	return "t" + strconv.Itoa(n), time.Unix(int64(n), 0).UTC()
}

func (m *teamRows) Address(_ context.Context, bot string) (string, error) {
	if at, ok := m.seated[bot]; ok {
		return at, nil
	}
	return bot, nil
}

func (m *teamRows) Chart(context.Context, grn.GRN) (teammail.Chart, error) { return m.chart, nil }

func (m *teamRows) Send(_ context.Context, o grn.GRN, d teammail.Draft, settle teammail.Settle) (teammail.Piece, error) {
	r, err := settle(m.chart)
	if err != nil {
		return teammail.Piece{}, err
	}
	p := teammail.Piece{
		Org: o, Team: d.Team, TeamName: m.chart.Teams[d.Team].Name, Writer: d.Writer, WriterName: "Writer",
		Body: d.Body, InReplyTo: d.InReplyTo, Received: r.Received,
	}
	p.ID, p.CreatedAt = m.at(len(m.pieces) + len(m.answers) + 1)
	m.pieces = append(m.pieces, p)
	return p, nil
}

func (m *teamRows) Waiting(_ context.Context, _ grn.GRN, _ teammail.Selection, f listfilter.Filter) ([]teammail.Piece, error) {
	var out []teammail.Piece
	for _, p := range m.pieces {
		if p.AnsweredAt.IsZero() && follows(p.CreatedAt, p.ID, f.After) && len(out) < f.Limit {
			p.Body = ""
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *teamRows) Bodies(_ context.Context, _ grn.GRN, ids []string) (map[string]teammail.Said, error) {
	out := map[string]teammail.Said{}
	for _, id := range ids {
		out[id] = teammail.Said{Body: m.find(id).Body, Outside: m.find(id).Outside}
	}
	return out, nil
}

func (m *teamRows) find(id string) *teammail.Piece {
	for i := range m.pieces {
		if m.pieces[i].ID == id {
			return &m.pieces[i]
		}
	}
	return nil
}

func (m *teamRows) Piece(_ context.Context, _ grn.GRN, id string) (teammail.Piece, error) {
	p := m.find(id)
	if p == nil {
		return teammail.Piece{}, teammail.ErrNotFound
	}
	return *p, nil
}

func (m *teamRows) Take(_ context.Context, _ grn.GRN, id, holder string, settle teammail.SettleHeld) (teammail.Piece, error) {
	p := m.find(id)
	if p == nil {
		return teammail.Piece{}, teammail.ErrNotFound
	}
	if err := settle(m.chart, *p); err != nil {
		return teammail.Piece{}, err
	}
	p.Holder, p.HolderName, p.HeldAt = holder, "Holder", time.Unix(9, 0).UTC()
	for bot, at := range m.seated {
		if at == holder {
			p.HolderBot = bot
		}
	}
	return *p, nil
}

func (m *teamRows) Reply(ctx context.Context, o grn.GRN, id, holder string, by teammail.Party, body string, settle teammail.SettleHeld) (teammail.Answer, error) {
	p, err := m.Take(ctx, o, id, holder, settle)
	if err != nil {
		return teammail.Answer{}, err
	}
	m.find(id).AnsweredAt = time.Unix(9, 0)
	a := teammail.Answer{Org: o, Team: p.Team, TeamName: p.TeamName, By: by, ByName: "Holder", For: p.Writer.GRN, InReplyTo: id, Body: body}
	a.ID, a.CreatedAt = m.at(len(m.pieces) + len(m.answers) + 1)
	m.answers = append(m.answers, a)
	if m.answered != nil {
		m.answered()
	}
	return a, nil
}

func (m *teamRows) answersTo(who grn.GRN) []teammail.Answer {
	return slices.DeleteFunc(slices.Clone(m.answers), func(a teammail.Answer) bool { return a.For != who.String() || m.taken[a.ID] })
}

func (m *teamRows) Replies(_ context.Context, who grn.GRN, _ listfilter.Filter) ([]teammail.Answer, error) {
	return m.answersTo(who), nil
}

func (m *teamRows) AnswersWaiting(_ context.Context, _, who grn.GRN, f listfilter.Filter) ([]teammail.Answer, error) {
	return slices.DeleteFunc(m.answersTo(who), func(a teammail.Answer) bool { return !follows(a.CreatedAt, a.ID, f.After) }), nil
}

func (m *teamRows) TakeAnswer(_ context.Context, _, who grn.GRN, id string) error {
	if !slices.ContainsFunc(m.answersTo(who), func(a teammail.Answer) bool { return a.ID == id }) && !m.taken[id] {
		return teammail.ErrNotFound
	}
	m.taken[id] = true
	return nil
}

// teamMailFixture has the team Payments under Operations, whose members
// and bots are those of contactFixture. Its owner is Admin.
type teamMailFixture struct {
	*contactFixture
	mail         *teamRows
	pay, ops     grn.GRN
	admin, kim   *http.Cookie
	kimGRN, seat string
}

func newTeamMailFixture(t *testing.T) *teamMailFixture {
	t.Helper()
	f := &teamMailFixture{contactFixture: newContactFixture(t)}
	f.pay, f.ops = grn.New(f.f.slug, "group", "pay"), grn.New(f.f.slug, "group", "ops")
	f.admin, f.kim, f.kimGRN = f.f.admin, f.f.member, userGRNOf("member-sub").String()
	f.seat = grn.New(f.f.slug, "seat", f.contactFixture.seat).String()
	f.mail = &teamRows{taken: map[string]bool{}, seated: map[string]string{f.bot.String(): f.seat}, chart: teammail.Chart{
		Admins: []string{userGRNOf("admin-sub").String()},
		Teams: map[string]teammail.Place{
			f.pay.String(): {Name: "Payments", Parent: f.ops.String()}, f.ops.String(): {Name: "Operations"},
		},
	}}
	f.f.server.WithTeamMail(teammail.NewService(f.mail))
	return f
}

// receives has the bot receive for team, or whoever who is.
func (f *teamMailFixture) receives(team grn.GRN, who teammail.Party) {
	place := f.mail.chart.Teams[team.String()]
	place.Contact = who
	f.mail.chart.Teams[team.String()] = place
}

func (f *teamMailFixture) theBot() teammail.Party {
	return teammail.Party{GRN: f.bot.String(), Seat: f.seat, Owner: f.kimGRN}
}

func (f *teamMailFixture) send(t *testing.T, team grn.GRN, body string, who *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return f.f.do(t, "POST", f.f.path("/groups/"+team.Identifier+"/mail"), body, who)
}

func (f *teamMailFixture) bots(t *testing.T, method, rest, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.contactFixture.send(t, method, f.f.path("/registered-bots/"+f.slug+"/mail"+rest), body,
		f.issueFor(t, f.bot, message.ActionSend, org.ActionGroupRead, org.ActionOrgMemberList), f.proving)
}

// TestTeamMail_APersonWritesAndTheTeamAnswers follows a piece from who
// wrote it to who holds and answers it, and back.
func TestTeamMail_APersonWritesAndTheTeamAnswers(t *testing.T) {
	f := newTeamMailFixture(t)
	rec := f.send(t, f.pay, `{"body":"Refund this."}`, f.kim)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	sent := decodeBody[apigen.TeamMailSent](t, rec)
	assert.Equal(t, f.pay.String(), sent.Team)
	assert.Nil(t, sent.ReceivedBy, "the owners and administrators receive it")

	rec = f.f.do(t, "GET", "/v1/me/team-mail", "", f.kim)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.TeamMailList](t, rec).Mail, "who wrote it does not receive it")
	rec = f.f.do(t, "GET", "/v1/me/team-mail", "", f.admin)
	list := decodeBody[apigen.TeamMailList](t, rec)
	require.Len(t, list.Mail, 1, rec.Body.String())
	assert.Equal(t, f.kimGRN, list.Mail[0].From.Id)
	assert.Equal(t, "Payments", *list.Mail[0].Team.Name)
	assert.Nil(t, list.Mail[0].HeldAt)
	assert.Nil(t, list.NextPageToken)
	assert.NotEmpty(t, *list.Orgs)

	at := f.f.path("/team-mail/" + sent.Id)
	assert.Equal(t, http.StatusNotFound, f.f.do(t, "POST", at+"/taking", "", f.kim).Code)
	rec = f.f.do(t, "POST", at+"/taking", "", f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	held := decodeBody[apigen.TeamMail](t, rec)
	assert.Equal(t, userGRNOf("admin-sub").String(), held.Holder.Id)
	assert.NotNil(t, held.HeldAt)

	assert.Equal(t, http.StatusBadRequest, f.f.do(t, "POST", at+"/reply", `{"body":""}`, f.admin).Code)
	rec = f.f.do(t, "POST", at+"/reply", `{"body":"Done."}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = f.f.do(t, "POST", at+"/reply", `{"body":"Done."}`, f.admin)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "mail.answered")

	f.refuse(org.ActionOrgMemberList, orgGRNOf(f.f.slug))
	f.refuse(org.ActionGroupRead, f.pay)
	rec = f.f.do(t, "GET", "/v1/me/team-replies", "", f.kim)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	replies := decodeBody[apigen.TeamReplyList](t, rec).Replies
	require.Len(t, replies, 1)
	assert.Equal(t, "Done.", replies[0].Body)
	assert.Equal(t, sent.Id, replies[0].InReplyTo)
	assert.Nil(t, replies[0].By, "whom the reader may not see is not named")
	assert.Nil(t, replies[0].Team.Name)

	assert.Equal(t, http.StatusNotFound, f.send(t, f.pay, `{"body":"Hello?"}`, f.kim).Code, "a team one may not read is not there")
}

// TestTeamMail_AStoredAnswerIsNoError has the policy service fail once
// the answer is stored: the answer is told, without the names nobody
// could ask about, and is not to be sent again.
func TestTeamMail_AStoredAnswerIsNoError(t *testing.T) {
	f := newTeamMailFixture(t)
	f.receives(f.pay, f.theBot())
	require.Equal(t, http.StatusCreated, f.send(t, f.pay, `{"body":"Refund this."}`, f.admin).Code)
	require.Equal(t, http.StatusCreated, f.send(t, f.ops, `{"body":"Refund that."}`, f.kim).Code)
	f.mail.answered = func() {
		f.f.decisions.ExpectedCalls = nil
		f.f.answers(func(policydecision.Question) (bool, error) { return false, assert.AnError })
	}
	rec := f.bots(t, "POST", "/"+f.mail.pieces[0].ID+"/reply", `{"body":"Done."}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Nil(t, decodeBody[apigen.BotMail](t, rec).Team.Name)
	rec = f.f.do(t, "POST", f.f.path("/team-mail/"+f.mail.pieces[1].ID+"/reply"), `{"body":"Done."}`, f.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	reply := decodeBody[apigen.TeamReply](t, rec)
	assert.Nil(t, reply.Team.Name)
	assert.Equal(t, userGRNOf("admin-sub").String(), reply.By.Id, "one is told of themself")
}

// TestTeamMail_WhoReceivesIsSaidAsFarAsItMayBeRead holds receivedBy the
// same at a send, among the contacts and on the team, and that it goes
// where a team on the way is hidden.
func TestTeamMail_WhoReceivesIsSaidAsFarAsItMayBeRead(t *testing.T) {
	f := newTeamMailFixture(t)
	f.receives(f.ops, teammail.Party{GRN: userGRNOf("reader-sub").String(), Owner: userGRNOf("reader-sub").String()})
	said := func() []*apigen.ContactName {
		t.Helper()
		rec := f.send(t, f.pay, `{"body":"Refund this."}`, f.kim)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		out := []*apigen.ContactName{decodeBody[apigen.TeamMailSent](t, rec).ReceivedBy}
		rec = f.f.do(t, "GET", f.f.path("/contacts/search?q=payments"), "", f.kim)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		team := find(decodeBody[apigen.ContactSearch](t, rec).Found, f.pay.String())
		require.NotNil(t, team)
		assert.Equal(t, []apigen.ContactAccepts{apigen.ContactAcceptsMail}, team.Accepts)
		rec = f.f.do(t, "GET", f.f.path("/contacts/lookup?id="+url.QueryEscape(f.pay.String())), "", f.kim)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		looked := decodeBody[apigen.ContactLookup](t, rec).Entries[0].Contact
		assert.Equal(t, team.ReceivedBy, looked.ReceivedBy)
		return append(out, team.ReceivedBy)
	}
	for _, by := range said() {
		require.NotNil(t, by)
		assert.Equal(t, f.ops.String(), by.Id)
		assert.Equal(t, "Operations", *by.Name)
	}
	f.refuse(org.ActionGroupRead, f.ops)
	for _, by := range said() {
		assert.Nil(t, by)
	}
}

// TestTeamMail_ABotThatReceivesHasItAmongItsMail follows a piece a bot
// receives for a team by the routes of its own mail.
func TestTeamMail_ABotThatReceivesHasItAmongItsMail(t *testing.T) {
	f := newTeamMailFixture(t)
	f.receives(f.pay, f.theBot())
	require.Equal(t, http.StatusCreated, f.send(t, f.pay, `{"body":"Refund this."}`, f.admin).Code)
	own := f.f.do(t, "POST", f.f.path("/registered-bots/"+f.slug+"/mail"), `{"body":"To you."}`, f.admin)
	require.Equal(t, http.StatusCreated, own.Code)

	rec := f.bots(t, "GET", "", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, decodeBody[apigen.BotMailList](t, rec).Mail, 1, "a client of before is told of none of it")
	rec = f.bots(t, "GET", "?teamMail=true", "")
	list := decodeBody[apigen.BotMailList](t, rec)
	require.Len(t, list.Mail, 2, rec.Body.String())
	piece := list.Mail[1]
	assert.Equal(t, apigen.BotMailTeam{Id: f.pay.String(), Name: piece.Team.Name, Side: apigen.BotMailToTeam}, *piece.Team)
	assert.Equal(t, "Payments", *piece.Team.Name)
	assert.Equal(t, userGRNOf("admin-sub").String(), piece.Person)

	// The pages tell each once, whichever list it is of.
	rec = f.bots(t, "GET", "?teamMail=true&pageSize=1", "")
	first := decodeBody[apigen.BotMailList](t, rec)
	require.Len(t, first.Mail, 1)
	require.NotNil(t, first.NextPageToken)
	rec = f.bots(t, "GET", "?teamMail=true&pageSize=1&pageToken="+*first.NextPageToken, "")
	second := decodeBody[apigen.BotMailList](t, rec)
	require.Len(t, second.Mail, 1)
	assert.Equal(t, []string{list.Mail[0].Id, list.Mail[1].Id}, []string{first.Mail[0].Id, second.Mail[0].Id})
	assert.Nil(t, second.NextPageToken)

	require.Equal(t, http.StatusNoContent, f.bots(t, "POST", "/"+piece.Id+"/taking", "").Code)
	// A token that reads nothing else still tells a bot what it holds
	// from what another does.
	rec = f.contactFixture.send(t, "GET", f.f.path("/registered-bots/"+f.slug+"/mail?teamMail=true"), "",
		f.issueFor(t, f.bot, message.ActionSend), f.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	held := decodeBody[apigen.BotMailList](t, rec).Mail[1]
	assert.Nil(t, held.Team.Name)
	require.NotNil(t, held.Holder, "it stays until it is answered")
	assert.Equal(t, f.seat, held.Holder.Id)
	rec = f.bots(t, "POST", "/"+piece.Id+"/reply", `{"body":"Done."}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	answer := decodeBody[apigen.BotMail](t, rec)
	assert.Equal(t, apigen.Out, answer.Direction)
	assert.Equal(t, userGRNOf("admin-sub").String(), answer.Person)
	assert.Equal(t, piece.Id, *answer.InReplyTo)
	assert.Equal(t, http.StatusConflict, f.bots(t, "POST", "/"+piece.Id+"/reply", `{"body":"Done."}`).Code)
	assert.Equal(t, http.StatusNotFound, f.bots(t, "POST", "/nothing/taking", "").Code)
	assert.Equal(t, http.StatusNotFound, f.bots(t, "POST", "/nothing/reply", `{"body":"Done."}`).Code)
}

// TestTeamMail_ABotWritesByWhatItMaySend holds what a bot's mail to a
// team is asked of, and that it reads the answer in its own mail.
func TestTeamMail_ABotWritesByWhatItMaySend(t *testing.T) {
	f := newTeamMailFixture(t)
	write := func(scope ...string) *httptest.ResponseRecorder {
		return f.contactFixture.send(t, "POST", f.f.path("/groups/pay/mail"), `{"body":"Refund this."}`, f.issueFor(t, f.bot, scope...), f.proving)
	}
	assert.Equal(t, http.StatusForbidden, write(org.ActionGroupRead).Code)
	f.refuse(org.ActionGroupRead, f.pay)
	rec := write(message.ActionSend)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	id := decodeBody[apigen.TeamMailSent](t, rec).Id
	f.refuse(message.ActionSend, f.pay)
	assert.Equal(t, http.StatusNotFound, write(message.ActionSend, org.ActionGroupRead).Code)

	reply := f.f.path("/team-mail/" + id + "/reply")
	f.refuse(org.ActionBotRead, f.bot)
	rec = f.f.do(t, "POST", reply, `{"body":"Done."}`, f.admin)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "mail.writer_refused")
	assert.Empty(t, f.mail.pieces[0].Holder, "and it is free as it was")
	delete(f.refused, contact.Question{Action: org.ActionBotRead, On: f.bot.String()})
	require.Equal(t, http.StatusCreated, f.f.do(t, "POST", reply, `{"body":"Done."}`, f.admin).Code)

	rec = f.bots(t, "GET", "", "")
	list := decodeBody[apigen.BotMailList](t, rec)
	require.Len(t, list.Mail, 1, rec.Body.String())
	assert.Equal(t, apigen.BotMailFromTeam, list.Mail[0].Team.Side)
	assert.Nil(t, list.Mail[0].Team.Name)
	assert.Equal(t, userGRNOf("admin-sub").String(), list.Mail[0].Person)
	assert.Equal(t, id, *list.Mail[0].InReplyTo)
	f.refuse(org.ActionOrgMemberList, orgGRNOf(f.f.slug))
	rec = f.bots(t, "GET", "", "")
	assert.Equal(t, f.pay.String(), decodeBody[apigen.BotMailList](t, rec).Mail[0].Person, "the team, where it may not see who")
	assert.Equal(t, http.StatusNotFound, f.bots(t, "POST", "/"+list.Mail[0].Id+"/reply", `{"body":"Thanks."}`).Code)
	require.Equal(t, http.StatusNoContent, f.bots(t, "POST", "/"+list.Mail[0].Id+"/taking", "").Code)
	rec = f.bots(t, "GET", "", "")
	assert.Empty(t, decodeBody[apigen.BotMailList](t, rec).Mail)
}

// TestTeamMail_ABotThatReceivesIsAskedAboutForTheWriter holds the
// questions of ADR-0394 decision 10: of a person whether they may read
// the bot, and of two bots whether each may write to the other.
func TestTeamMail_ABotThatReceivesIsAskedAboutForTheWriter(t *testing.T) {
	f := newTeamMailFixture(t)
	other := grn.New(f.f.slug, "bot", "decl-1")
	f.receives(f.pay, teammail.Party{GRN: other.String(), Owner: orgGRNOf(f.f.slug).String()})
	about := func() []policydecision.Question {
		return slices.DeleteFunc(slices.Clone(f.seen), func(q policydecision.Question) bool { return q.Resource != other && q.Resource != f.bot })
	}
	require.Equal(t, http.StatusCreated, f.send(t, f.pay, `{"body":"a"}`, f.admin).Code)
	assert.Equal(t, []policydecision.Question{
		{Subject: userGRNOf("admin-sub"), Action: org.ActionBotRead, Resource: other, Probe: true},
	}, about())

	f.seen = nil
	rec := f.contactFixture.send(t, "POST", f.f.path("/groups/pay/mail"), `{"body":"b"}`, f.issueFor(t, f.bot, message.ActionSend), f.proving)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, []policydecision.Question{
		{Subject: userGRNOf("member-sub"), Actor: f.bot, Action: org.ActionBotRead, Resource: other, Probe: true},
		{Subject: userGRNOf("member-sub"), Actor: f.bot, Action: message.ActionSend, Resource: other, Probe: true},
		{Subject: orgGRNOf(f.f.slug), Actor: other, Action: message.ActionSend, Resource: f.bot, Probe: true},
	}, about())
	f.refuse(message.ActionSend, f.bot)
	rec = f.f.do(t, "GET", "/v1/me/team-mail", "", f.admin)
	assert.Len(t, decodeBody[apigen.TeamMailList](t, rec).Mail, 1, "what the bot may not answer goes to the next: %s", rec.Body)
}

// TestTeamMail_ABotsPageHoldsBackWhatComesAfterWhereItStopped has more
// that is not the bot's than one read looks through, then a piece of its
// team's, then a team's answer to it: the answer waits for the page that
// has the piece before it, and an empty page still says where to go on.
func TestTeamMail_ABotsPageHoldsBackWhatComesAfterWhereItStopped(t *testing.T) {
	f := newTeamMailFixture(t)
	f.receives(f.pay, f.theBot())
	admin := teammail.Party{GRN: userGRNOf("admin-sub").String(), Owner: userGRNOf("admin-sub").String()}
	for n := range teammail.MaxScanned + 1 {
		team := f.ops
		if n == teammail.MaxScanned {
			team = f.pay
		}
		p := teammail.Piece{Team: team.String(), Writer: admin, Body: "piece", Received: teammail.ByAdmins}
		p.ID, p.CreatedAt = f.mail.at(n + 1)
		f.mail.pieces = append(f.mail.pieces, p)
	}
	a := teammail.Answer{Org: orgGRNOf(f.f.slug), Team: f.ops.String(), By: admin, For: f.bot.String(), InReplyTo: "t0", Body: "answer"}
	a.ID, a.CreatedAt = f.mail.at(teammail.MaxScanned + 2)
	f.mail.answers = append(f.mail.answers, a)

	first := decodeBody[apigen.BotMailList](t, f.bots(t, "GET", "?teamMail=true", ""))
	assert.Empty(t, first.Mail)
	require.NotNil(t, first.NextPageToken)
	second := decodeBody[apigen.BotMailList](t, f.bots(t, "GET", "?teamMail=true&pageToken="+*first.NextPageToken, ""))
	require.Len(t, second.Mail, 2)
	assert.Equal(t, []string{"piece", "answer"}, []string{second.Mail[0].Body, second.Mail[1].Body})
	assert.Nil(t, second.NextPageToken)

	// A person's list goes on from there in the same way.
	f.mail.chart.Admins = nil
	f.receives(f.pay, teammail.Party{GRN: f.kimGRN, Owner: f.kimGRN})
	mine := decodeBody[apigen.TeamMailList](t, f.f.do(t, "GET", "/v1/me/team-mail", "", f.kim))
	assert.Empty(t, mine.Mail)
	require.NotNil(t, mine.NextPageToken)
	mine = decodeBody[apigen.TeamMailList](t, f.f.do(t, "GET", "/v1/me/team-mail?pageToken="+*mine.NextPageToken, "", f.kim))
	assert.Len(t, mine.Mail, 1)
	assert.Nil(t, mine.NextPageToken)
}
