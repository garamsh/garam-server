package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/grn"
)

// askedSends records what a request was told of the run that asked.
type askedSends struct {
	agentemail.Sends
	asking []agentemail.Asking
}

func (a *askedSends) Admit(context.Context, grn.GRN, grn.GRN, agentemail.Asked) error { return nil }

func (a *askedSends) Ask(_ context.Context, _, _ grn.GRN, m agentemail.Making) (agentemail.Send, bool, error) {
	a.asking = append(a.asking, m.Asking)
	return agentemail.Send{ID: m.Asked.ID, State: agentemail.SendWaiting}, true, nil
}

// A send is judged by the run of the token: an owner's run is a person's
// only where the owner sent its words, and its mark goes with it.
func TestSendBotEmail_TellsWhatBeganTheRunAndWhetherItIsMarked(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	sends := &askedSends{}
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
	}
}
