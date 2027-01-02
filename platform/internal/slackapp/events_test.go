package slackapp_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/grn"
)

func sign(secret string, at time.Time, body string) (string, string) {
	seconds := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + seconds + ":" + body))
	return seconds, "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestApp_Signed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	app := slackapp.App{ID: "A1", SigningSecrets: [][]byte{[]byte("old"), []byte("next")}}
	body := `{"type":"event_callback"}`
	for name, c := range map[string]struct {
		secret, body string
		at           time.Time
		change       func(at, signature string) (string, string)
		want         bool
	}{
		"by the secret there is":                {secret: "old", at: now, want: true},
		"by the one that takes its place":       {secret: "next", at: now, want: true},
		"four minutes ago":                      {secret: "old", at: now.Add(-4 * time.Minute), want: true},
		"six minutes ago":                       {secret: "old", at: now.Add(-6 * time.Minute)},
		"six minutes ahead":                     {secret: "old", at: now.Add(6 * time.Minute)},
		"by another secret":                     {secret: "another", at: now},
		"over another body":                     {secret: "old", at: now, body: `{"type":"event_callback" }`},
		"with no signature":                     {secret: "old", at: now, change: func(at, _ string) (string, string) { return at, "" }},
		"with a signature of no version":        {secret: "old", at: now, change: func(at, s string) (string, string) { return at, s[len("v0="):] }},
		"with a part of the signature":          {secret: "old", at: now, change: func(at, s string) (string, string) { return at, s[:20] }},
		"with no time":                          {secret: "old", at: now, change: func(_, s string) (string, string) { return "", s }},
		"at another time than it was signed at": {secret: "old", at: now, change: func(at, s string) (string, string) { return at[:len(at)-1] + "1", s }},
	} {
		t.Run(name, func(t *testing.T) {
			signed := body
			if c.body != "" {
				signed = c.body
			}
			at, signature := sign(c.secret, c.at, signed)
			if c.change != nil {
				at, signature = c.change(at, signature)
			}
			assert.Equal(t, c.want, app.Signed(at, signature, []byte(body), now))
		})
	}
	at, signature := sign("", now, body)
	assert.False(t, slackapp.App{ID: "A1"}.Signed(at, signature, []byte(body), now), "an app with no secret is signed for by nobody")
}

// rows is one workspace, T1, installed at 1000 seconds, whose member is
// linked as U1.
type rows struct {
	ended    bool
	unlinked []string
	taken    []string
	err      error
}

func (r *rows) workspace() slackapp.Workspace {
	return slackapp.Workspace{Team: "T1", Connection: "slack", BotUser: "UBOT", InstalledAt: time.Unix(1000, 0)}
}

func (r *rows) Writer(_ context.Context, team, user string) (slackapp.Workspace, grn.GRN, error) {
	if r.err != nil {
		return slackapp.Workspace{}, grn.GRN{}, r.err
	}
	if team != "T1" {
		return slackapp.Workspace{}, grn.GRN{}, slackapp.ErrNotConnected
	}
	if user != "U1" {
		return r.workspace(), grn.GRN{}, nil
	}
	return r.workspace(), grn.New(grn.RootOwner, "user", "ada"), nil
}

func (r *rows) End(_ context.Context, team, eventID string, of func(slackapp.Workspace) bool) (bool, error) {
	if r.err != nil || team != "T1" || !of(r.workspace()) {
		return false, r.err
	}
	r.ended, r.taken = true, append(r.taken, eventID)
	return true, nil
}

func (r *rows) EndLinks(_ context.Context, _, eventID string, people []string, _ time.Time) (bool, error) {
	r.unlinked, r.taken = append(r.unlinked, people...), append(r.taken, eventID)
	return true, r.err
}

// noWords keeps nothing.
type noWords struct{}

func (noWords) Hear(context.Context, slackapp.Heard) (slackapp.Hearing, error) {
	return slackapp.HeardNothing, nil
}
func (noWords) Tell(context.Context, slackapp.Notice) error                              { return nil }
func (noWords) PassBy(context.Context, slackapp.Workspace, string, string, string) error { return nil }
func (noWords) Gone(context.Context, slackapp.Workspace, string, string) error           { return nil }
func (noWords) SweepWords(context.Context, time.Time) error                              { return nil }

func TestService_Take(t *testing.T) {
	message := func(authorization, from, shared string) string {
		return `{"type":"event_callback","api_app_id":"A1","event_id":"Ev1","event_time":2000,"team_id":"` + from + `",
			"authorizations":[` + authorization + `],` + shared + `
			"event":{"type":"app_mention","channel":"C1","team":"` + from + `","user":"U1","text":"<@UBOT> hi","ts":"1.1"}}`
	}
	const ours = `{"team_id":"T1","user_id":"UBOT"}`
	const notShared = `"is_ext_shared_channel":false,`
	end := func(event, at string) string {
		return `{"type":"event_callback","api_app_id":"A1","event_id":"Ev1","event_time":` + at + `,"team_id":"T1","event":` + event + `}`
	}
	for name, c := range map[string]struct {
		body, cameTo string
		ended        bool
		unlinked     []string
	}{
		"a member's call":                              {body: message(ours, "T1", notShared), cameTo: slackapp.CameToMemberCall},
		"a call from another company's workspace":      {body: message(ours, "T9", `"is_ext_shared_channel":true,`), cameTo: slackapp.CameToOtherCall},
		"one for a workspace that is not connected":    {body: message(`{"team_id":"T9"}`, "T1", notShared), cameTo: slackapp.CameToNothing},
		"one that says for which installation by none": {body: message(``, "T1", notShared), cameTo: slackapp.CameToNothing},
		"one for an installation over an organization": {body: message(`{"team_id":"T1","is_enterprise_install":true}`, "T1", notShared), cameTo: slackapp.CameToNothing},
		"the app was removed":                          {body: end(`{"type":"app_uninstalled"}`, "2000"), cameTo: slackapp.CameToEnd, ended: true},
		"an earlier installation was removed":          {body: end(`{"type":"app_uninstalled"}`, "999"), cameTo: slackapp.CameToNothing},
		"the app's own token was revoked":              {body: end(`{"type":"tokens_revoked","tokens":{"oauth":["U1"],"bot":["UBOT"]}}`, "2000"), cameTo: slackapp.CameToEnd, ended: true},
		"a person's token was revoked":                 {body: end(`{"type":"tokens_revoked","tokens":{"oauth":["U1","U2"]}}`, "2000"), cameTo: slackapp.CameToUnlink, unlinked: []string{"U1", "U2"}},
		"another app's user's token was revoked":       {body: end(`{"type":"tokens_revoked","tokens":{"bot":["UOLD"]}}`, "2000"), cameTo: slackapp.CameToNothing},
		"an event the app is not registered for":       {body: end(`{"type":"team_join"}`, "2000"), cameTo: slackapp.CameToNothing},
		"one whose person is a whole object":           {body: end(`{"type":"user_change","user":{"id":"U1"}}`, "2000"), cameTo: slackapp.CameToNothing},
		"a message whose person is one":                {body: strings.Replace(message(ours, "T1", notShared), `"user":"U1"`, `"user":{"id":"U1"}`, 1), cameTo: slackapp.CameToNothing},
		"a revocation that lists nobody by name":       {body: end(`{"type":"tokens_revoked","tokens":[]}`, "2000"), cameTo: slackapp.CameToNothing},
		"an envelope of another form":                  {body: `{"type":"event_callback","api_app_id":"A1","event_id":7}`, cameTo: slackapp.CameToNothing},
	} {
		t.Run(name, func(t *testing.T) {
			store, came := &rows{}, ""
			s := slackapp.NewService(slackapp.Config{App: slackapp.App{ID: "A1"}, Store: store, Words: noWords{}, Count: func(_, cameTo string) { came = cameTo }})

			challenge, err := s.Take(t.Context(), []byte(c.body))

			require.NoError(t, err)
			assert.Empty(t, challenge)
			assert.Equal(t, c.cameTo, came)
			assert.Equal(t, c.ended, store.ended)
			assert.Equal(t, c.unlinked, store.unlinked)
		})
	}
}

func TestService_TakeAnswersTheQuestionOfTheAddressAndNoOtherApp(t *testing.T) {
	s := slackapp.NewService(slackapp.Config{App: slackapp.App{ID: "A1"}, Store: &rows{}, Words: noWords{}})

	challenge, err := s.Take(t.Context(), []byte(`{"type":"url_verification","challenge":"c1","token":"x"}`))
	require.NoError(t, err)
	assert.Equal(t, "c1", challenge)

	for _, body := range []string{`{"type":"event_callback","api_app_id":"A2","event_id":"Ev1"}`, `{"type":"event_callback","event_id":"Ev1"}`, `[]`, `{`} {
		_, err := s.Take(t.Context(), []byte(body))
		assert.ErrorIs(t, err, slackapp.ErrNotForApp, body)
	}
}

func TestService_TakeFailsWhereTheDatabaseDoes(t *testing.T) {
	away := errors.New("away")
	s := slackapp.NewService(slackapp.Config{App: slackapp.App{ID: "A1"}, Store: &rows{err: away}})

	_, err := s.Take(t.Context(), []byte(`{"type":"event_callback","api_app_id":"A1","event_id":"Ev1","event_time":2000,"team_id":"T1","event":{"type":"app_uninstalled"}}`))

	require.ErrorIs(t, err, away)
}
