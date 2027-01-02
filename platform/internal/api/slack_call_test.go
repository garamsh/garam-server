package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/call"
	"github.com/garamsh/garam/lib/grn"
)

// oneChannel is a workspace with one channel, which everybody is in, read
// just now.
type oneChannel struct {
	slackapp.ChannelStore
	channel slackapp.Channel
}

func (o oneChannel) WorkspaceOf(context.Context, grn.GRN) (slackapp.Workspace, error) {
	return slackapp.Workspace{Team: "T1", BotUser: "UBOT"}, nil
}

func (o oneChannel) Channels(context.Context, slackapp.Workspace, []uuid.UUID) ([]slackapp.Channel, error) {
	return []slackapp.Channel{o.channel}, nil
}

func (o oneChannel) Person(context.Context, grn.GRN, grn.GRN) (slackapp.Person, bool, error) {
	return slackapp.Person{}, false, nil
}

// askedCalls answers calls, and keeps what was asked.
type askedCalls struct {
	calls []call.Call
	asked []call.Listing
}

func (a *askedCalls) Listed(_ context.Context, _, _ grn.GRN, l call.Listing) ([]call.Call, int, error) {
	a.asked = append(a.asked, l)
	return a.calls, len(a.calls), nil
}

func (a *askedCalls) ChannelsOf(_ context.Context, _ grn.GRN, runs []string) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	for _, run := range runs {
		out[run] = a.calls[0].Channel
	}
	return out, nil
}

// talliedTasks is an Inbox with no task, in an organization whose members all
// are there.
type talliedTasks struct{ *runTasks }

func (talliedTasks) ActiveOf(_ context.Context, _ grn.GRN, ids []string) ([]string, error) {
	return ids, nil
}

// calledInSlack is a bot that its owner called and somebody else did.
func calledInSlack(t *testing.T) (runReading, *askedCalls) {
	t.Helper()
	d, tasks := newRunTasks(t)
	channel := uuid.New()
	thread := d.bot.String() + "/slack-thread/"
	at := slackapp.Workspace{Team: "T1", BotUser: "UBOT"}
	said := func(who grn.GRN, ago time.Duration) call.Call {
		return call.Call{ID: uuid.New(), Row: uuid.New(), Link: thread + uuid.NewString(), Caller: who, Workspace: at, Channel: channel,
			At: time.Now().Add(-ago), NotGiven: 2, Messages: []call.Message{
				{Who: who, Text: "the deck &amp; the sheet", At: time.Now(), LeftOut: true},
				{Who: who, Text: "<@UBOT> the figures\nplease", At: time.Now(), Asks: true},
			}}
	}
	calls := &askedCalls{calls: []call.Call{said(userGRNOf("member-sub"), 0), said(userGRNOf("another-sub"), time.Hour)}}
	d.f.server.WithTasks(talliedTasks{tasks}).WithSlackCalls(calls).WithSlackChannels(slackapp.NewChannels(slackapp.ChannelsConfig{
		Store:  oneChannel{channel: slackapp.Channel{ID: channel, Slack: "C1", Facts: slackapp.Facts{Name: "general"}, ReadAt: time.Now()}},
		Logger: slog.New(slog.DiscardHandler), Now: time.Now,
	}))
	return d, calls
}

// reads is what the owner of the bot is answered at path in a browser.
func (d runReading) reads(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, d.f.sessions.Create(t.Context(), token, authn.NewSession(userGRNOf("member-sub"), time.Hour)))
	rec := d.f.do(t, http.MethodGet, d.f.path("/bots/"+d.slug+path), "", &http.Cookie{Name: "garam_session", Value: token})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec
}

// shownRuns answers runs as the board's.
type shownRuns struct {
	*heldRuns
	runs []botrun.Shown
}

func (s shownRuns) Shown(context.Context, botrun.ShownQuery) ([]botrun.Shown, error) {
	return s.runs, nil
}

// A run of a call says to who called where it was, and nothing of it to who
// may configure the bot (ADR-0478 decision 13).
func TestSlackCalls_TheBoardTellsWhoCalledWhere(t *testing.T) {
	d, _ := calledInSlack(t)
	run := func(asked bool) botrun.Shown {
		return botrun.Shown{ID: uuid.NewString(), Kind: botrun.KindSlack, State: botrun.Running, BegunAt: time.Now(),
			Askers: []string{userGRNOf("another-sub").String()}, Asked: asked}
	}
	d.f.server.WithBotRuns(shownRuns{heldRuns: d.held, runs: []botrun.Shown{run(true), run(false)}})
	runs := decodeBody[apigen.BotRunList](t, d.reads(t, "/runs")).Runs
	require.Len(t, runs, 2)
	require.NotNil(t, runs[0].Slack)
	assert.Equal(t, apigen.SlackCall{Channel: apigen.SlackChannelLabel{Name: new("general")}}, *runs[0].Slack)
	assert.NotNil(t, runs[0].Askers)
	assert.Equal(t, apigen.BotRunSlack, runs[1].Kind)
	assert.Nil(t, runs[1].Slack)
	assert.Nil(t, runs[1].Askers)
	assert.Nil(t, runs[1].Outside)
}

// A bot's Inbox says of a call from Slack all of it to who called, and to
// anyone else who reads the list that there was one (ADR-0478 decision 13).
func TestSlackCalls_TheInboxTellsWhoCalledAlone(t *testing.T) {
	d, calls := calledInSlack(t)
	me := userGRNOf("member-sub")
	hidden := decodeBody[apigen.Inbox](t, d.reads(t, "/inbox"))
	assert.Empty(t, hidden.Rows, "a screen that does not say that it deletes is given none")
	assert.Empty(t, calls.asked)
	rec := d.reads(t, "/inbox?forgets=true")
	require.Len(t, calls.asked, 1)
	assert.Equal(t, me, calls.asked[0].Reader)
	assert.Empty(t, calls.asked[0].Run)

	inbox := decodeBody[apigen.Inbox](t, rec)
	require.Len(t, inbox.Rows, 2)
	assert.Equal(t, 2, inbox.Unread)
	mine, others := inbox.Rows[0], inbox.Rows[1]
	assert.Equal(t, apigen.InboxSlack, mine.Kind)
	assert.Equal(t, apigen.InboxSubject{Type: apigen.InboxOfSlackCall, Id: calls.calls[0].ID.String()}, mine.Of)
	assert.Equal(t, apigen.LinkPreviewRead, mine.Preview)
	assert.Equal(t, "@garam the figures", *mine.Line)
	assert.Equal(t, me.String(), mine.From.Id)
	assert.False(t, *mine.Outside)
	assert.False(t, *mine.Started)
	require.NotNil(t, mine.Slack)
	assert.Equal(t, "general", *mine.Slack.Channel.Name)
	assert.Equal(t, 2, *mine.Slack.NotGiven)
	require.Len(t, *mine.Slack.Messages, 2)
	beside, asked := (*mine.Slack.Messages)[0], (*mine.Slack.Messages)[1]
	assert.Equal(t, "the deck & the sheet", beside.Text)
	assert.True(t, *beside.LeftOut)
	assert.False(t, beside.Asks)
	assert.Equal(t, "@garam the figures\nplease", asked.Text)
	assert.Nil(t, asked.LeftOut)
	assert.True(t, asked.Asks)

	assert.Equal(t, apigen.LinkPreviewHidden, others.Preview)
	assert.Nil(t, others.Slack)
	assert.Nil(t, others.From)
	assert.Nil(t, others.Title)
	assert.Nil(t, others.Line)
}

// A run of a call reads its own call, and no other run and no computer that
// has not said that it deletes reads any (garam ADR-0485 decision 12).
func TestSlackCalls_ARunReadsItsOwnAlone(t *testing.T) {
	d, calls := calledInSlack(t)
	path := "/bots/" + d.slug + "/inbox"
	rec := d.as(t, botrun.Standing{Kind: botrun.KindGiven}, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.Inbox](t, rec).Rows)
	assert.Empty(t, calls.asked)

	calls.calls = calls.calls[1:]
	rec = d.as(t, botrun.Standing{Kind: botrun.KindSlack}, http.MethodGet, path+"?started=true", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rows := decodeBody[apigen.Inbox](t, rec).Rows
	require.Len(t, rows, 1)
	assert.Len(t, *rows[0].Slack.Messages, 2)
	require.Len(t, calls.asked, 1)
	assert.NotEmpty(t, calls.asked[0].Run)
	assert.True(t, calls.asked[0].Reader.IsZero())
	assert.True(t, *calls.asked[0].Started)
}

// What a bot read in Slack is not kept past its days as a piece of its
// memory or as what it waits for.
func TestSlackCalls_ARunOfOneKeepsNothing(t *testing.T) {
	d, _ := calledInSlack(t)
	memory := "/cowork/memory/" + d.slug
	pages := "/cowork/memory-pages/" + d.slug
	for _, route := range [][3]string{
		{http.MethodPost, memory, `{"name":"Memo","parent":"/","type":"page"}`},
		{http.MethodPatch, memory + "/" + cleanMemo, `{"body":"x"}`},
		{http.MethodDelete, memory + "/" + cleanMemo, ""},
		{http.MethodPost, pages, `{"title":"Memo"}`},
		{http.MethodPatch, pages + "/" + cleanMemo, `{"version":1,"title":"Memo"}`},
		{http.MethodPost, pages + "/moved", `{"pages":[{"id":"` + cleanMemo + `","version":1}]}`},
	} {
		rec := d.as(t, botrun.Standing{Kind: botrun.KindSlack}, route[0], route[1], route[2])
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s: %s", route[0], route[1], rec.Body)
		assert.Contains(t, rec.Body.String(), "bot.run_restricted", route[1])
	}
	rec := d.as(t, botrun.Standing{Kind: botrun.KindSlack}, http.MethodGet, memory+"/"+cleanMemo, "")
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
