package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// slackRows is a database that says it was asked.
type slackRows struct {
	asked int
	err   error
}

func (r *slackRows) Writer(context.Context, string, string) (slackapp.Workspace, grn.GRN, error) {
	r.asked++
	return slackapp.Workspace{}, grn.GRN{}, slackapp.ErrNotConnected
}

func (r *slackRows) End(context.Context, string, string, func(slackapp.Workspace) bool) (bool, error) {
	r.asked++
	return false, r.err
}

func (r *slackRows) EndLinks(context.Context, string, string, []string, time.Time) (bool, error) {
	r.asked++
	return false, r.err
}

// readBody says whether it was read.
type readBody struct {
	io.Reader
	read bool
}

func (b *readBody) Read(p []byte) (int, error) {
	b.read = true
	return b.Reader.Read(p)
}

func (*readBody) Close() error { return nil }

// Nothing Slack did not sign, now and for this app, reaches the database,
// and it is not told what was wrong (ADR-0478 decision 2).
func TestSlackEvents(t *testing.T) {
	const uninstalled = `{"type":"event_callback","api_app_id":"A1","event_id":"Ev1","event_time":2000,"team_id":"T1","event":{"type":"app_uninstalled"}}`
	const question = `{"type":"url_verification","challenge":"c1"}`
	for name, c := range map[string]struct {
		body, signed string
		ago          time.Duration
		unsigned     bool
		unread       bool
		err          error
		want         int
		answer       string
		asked        int
	}{
		"an event":                           {body: uninstalled, want: 200, asked: 1},
		"a changed body":                     {body: uninstalled + " ", signed: uninstalled, want: 401},
		"six minutes old":                    {body: uninstalled, ago: 6 * time.Minute, unread: true, want: 401},
		"another app's":                      {body: strings.Replace(uninstalled, "A1", "A2", 1), want: 401},
		"no signature":                       {body: uninstalled, unsigned: true, unread: true, want: 401},
		"Slack's question, signed":           {body: question, want: 200, answer: `{"challenge":"c1"}`},
		"Slack's question, unsigned":         {body: question, unsigned: true, unread: true, want: 401},
		"more than Slack sends":              {body: strings.Repeat(" ", 1<<20) + uninstalled, want: 401},
		"one the database could not keep":    {body: uninstalled, err: errorx.New(errorx.KindUnavailable, "away"), want: 503, asked: 1},
		"one whose person is an object":      {body: strings.Replace(uninstalled, `"app_uninstalled"`, `"user_change","user":{"id":"U1"}`, 1), want: 200},
		"one of a type garam did not ask of": {body: strings.Replace(uninstalled, "app_uninstalled", "team_join", 1), want: 200},
	} {
		t.Run(name, func(t *testing.T) {
			rows := &slackRows{err: c.err}
			h := api.SlackEvents(slackapp.NewService(slackapp.Config{Store: rows,
				App: slackapp.App{ID: "A1", SigningSecrets: [][]byte{[]byte("signing")}}}))
			r := httptest.NewRequest(http.MethodPost, "/slack/events", nil)
			body := &readBody{Reader: strings.NewReader(c.body)}
			r.Body = body
			if !c.unsigned {
				signed := c.signed
				if signed == "" {
					signed = c.body
				}
				at := strconv.FormatInt(time.Now().Add(-c.ago).Unix(), 10)
				mac := hmac.New(sha256.New, []byte("signing"))
				mac.Write([]byte("v0:" + at + ":" + signed))
				r.Header.Set("X-Slack-Request-Timestamp", at)
				r.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
			}
			w := httptest.NewRecorder()

			h.ServeHTTP(w, r)

			assert.Equal(t, c.want, w.Code)
			assert.Equal(t, c.answer, strings.TrimSpace(w.Body.String()))
			assert.Equal(t, c.asked, rows.asked)
			assert.Equal(t, c.unread, !body.read, "what cannot be Slack's is refused before its body is read")
		})
	}
}
