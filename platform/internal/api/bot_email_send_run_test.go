package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// askedSends records what a request was told of the run that asked.
type askedSends struct {
	agentemail.Sends
	asking []agentemail.Asking
	named  [][]string
	files  [][]agentemail.OutFile
}

func (a *askedSends) Admit(context.Context, grn.GRN, grn.GRN, agentemail.Asked) error { return nil }

func (a *askedSends) Ask(_ context.Context, _, _ grn.GRN, m agentemail.Making) (agentemail.Send, bool, error) {
	a.asking = append(a.asking, m.Asking)
	a.named = append(a.named, m.Named)
	a.files = append(a.files, m.Files)
	return agentemail.Send{ID: m.Asked.ID, State: agentemail.SendWaiting}, true, nil
}

// A send is judged by the run of the token: an owner's run is a person's
// only where the owner sent its words, and its mark goes with it.
func TestSendBotEmail_TellsWhatBeganTheRunAndWhetherItIsMarked(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	sends, held := &askedSends{}, &heldRuns{begun: map[string]bool{}}
	d.f.server.WithBotRuns(held)
	// Who gave the work is named, as a run of it always names somebody.
	d.runs.askers = []string{userGRNOf("member-sub").String()}
	d.f.server.WithEmailSends(&agentemail.Outbound{
		Sends: sends, Logger: slog.New(slog.DiscardHandler),
		May: func(context.Context, grn.GRN, grn.GRN) error { return nil },
	})
	for name, of := range map[string]struct {
		run             botrun.Standing
		person, outside bool
	}{
		"an automation of the desktop's": {run: botrun.Standing{Kind: botrun.KindOwner}},
		"the owner's own words":          {run: botrun.Standing{Kind: botrun.KindOwner, ByPerson: true}, person: true},
		"a chat":                         {run: botrun.Standing{Kind: botrun.KindChat}, person: true},
		"work that was given":            {run: botrun.Standing{Kind: botrun.KindGiven}},
		"a marked run": {
			run: botrun.Standing{Kind: botrun.KindOwner, ByPerson: true, Outside: true}, person: true, outside: true,
		},
	} {
		of.run.ID = uuid.NewString()
		d.runs.standing[of.run.ID] = of.run
		sends.asking = nil
		rec := d.send(t, http.MethodPost, d.f.path("/bots/"+d.slug+"/email/sends"),
			`{"id":"`+uuid.NewString()+`","from":"`+uuid.NewString()+`","to":["kim@x.test"],"subject":"s","text":"t"}`,
			d.issueRun(t, of.run.ID, "iam:email.send"), d.proving)

		require.Equal(t, http.StatusCreated, rec.Code, "%s: %s", name, rec.Body.String())
		require.Len(t, sends.asking, 1, name)
		assert.Equal(t, agentemail.Asking{Run: of.run.ID, PersonBegan: of.person, Outside: of.outside}, sends.asking[0], name)
		// A send gives the run nobody's words, so it marks none.
		assert.Empty(t, held.marked, name)
	}
}

// A send of a run that goes by itself is asked of who asked in it too
// (ADR-0475 decision 6): one of them the policy does not let send has it
// refused, and nothing is recorded. A chat's askers bound only what
// manages the organization, so a send in a chat is not asked of them.
func TestSendBotEmail_IsRefusedWhereOneWhoAskedMayNotSend(t *testing.T) {
	d := newRunReading(t)
	sends := &askedSends{}
	d.f.server.WithEmailSends(&agentemail.Outbound{Sends: sends, Logger: slog.New(slog.DiscardHandler)})
	asker := userGRNOf("reader-sub")
	d.runs.askers = []string{asker.String()}
	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner}
	d.runs.standing[run.ID] = run
	send := func() *httptest.ResponseRecorder {
		return d.send(t, http.MethodPost, d.f.path("/bots/"+d.slug+"/email/sends"),
			`{"id":"`+uuid.NewString()+`","from":"`+uuid.NewString()+`","to":["kim@x.test"],"subject":"s","text":"t"}`,
			d.issueRun(t, run.ID, "iam:email.send"), d.proving)
	}

	rec := send()
	require.Equal(t, http.StatusCreated, rec.Code, "control: %s", rec.Body.String())
	require.Len(t, sends.asking, 1)

	d.f.probe = func(q policydecision.Question) bool { return q.Subject != asker }
	d.f.grants = d.f.probe
	rec = send()
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Len(t, sends.asking, 1)
}

// An email a run writes holds the line of each service it read that asks
// to be named, and one of a run that read none holds none.
func TestSendBotEmail_NamesTheServicesItsRunRead(t *testing.T) {
	d := newRunReading(t)
	sends := &askedSends{}
	connections := newMemConnections()
	d.f.server.
		WithConnections(connection.NewService(connections, connection.Config{Providers: connection.Providers{
			List: []connection.Provider{{ID: "mail", Attribution: &connection.Attribution{
				Name: "Mail", URL: "https://mail.example", Mark: "mail"}}}}})).
		WithEmailSends(&agentemail.Outbound{Sends: sends, Logger: slog.New(slog.DiscardHandler)})
	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner}
	d.runs.standing[run.ID] = run

	for _, read := range []bool{true, false} {
		connections.read, sends.named = nil, nil
		want := []string(nil)
		if read {
			connections.read = []connection.Read{{Connection: "post", Provider: "mail"}}
			want = []string{mailLine}
		}
		rec := d.send(t, http.MethodPost, d.f.path("/bots/"+d.slug+"/email/sends"),
			`{"id":"`+uuid.NewString()+`","from":"`+uuid.NewString()+`","to":["kim@x.test"],"subject":"s","text":"t"}`,
			d.issueRun(t, run.ID, "iam:email.send"), d.proving)

		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		assert.Equal(t, [][]string{want}, sends.named, "read: %v", read)
	}
}

// A run sends pages along as they are, two in one request made with one
// proof, where its token reads pages. Without that nothing is asked.
func TestSendBotEmail_GoesWithThePagesItNames(t *testing.T) {
	d := newRunReading(t)
	sends := &askedSends{}
	d.f.server.WithEmailSends(&agentemail.Outbound{Sends: sends, Logger: slog.New(slog.DiscardHandler)})
	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner}
	d.runs.standing[run.ID] = run
	of := "grn:" + d.bot.Organization + "/iam/document/"
	send := func(scope ...string) *httptest.ResponseRecorder {
		return d.send(t, http.MethodPost, d.f.path("/bots/"+d.slug+"/email/sends"),
			`{"id":"`+uuid.NewString()+`","from":"`+uuid.NewString()+`","to":["kim@x.test"],"subject":"s","text":"t",`+
				`"attachments":["`+of+cleanPage+`","`+of+markedPage+`"]}`,
			d.issueRun(t, run.ID, scope...), d.proving)
	}

	rec := send(org.ActionEmailSend, org.ActionDocumentRead)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Len(t, sends.files, 1)
	require.Len(t, sends.files[0], 2)
	assert.Equal(t, "Clean.md", sends.files[0][0].Name)
	assert.Equal(t, "Theirs.md", sends.files[0][1].Name)
	assert.Contains(t, string(sends.files[0][1].Content), "their words")

	rec = send(org.ActionEmailSend)
	assert.NotEqual(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Len(t, sends.files, 1)
}
