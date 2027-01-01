package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
)

// Internal: mailSetup and apiHandler are the composition root's, and no
// exported surface reaches them without starting a server.

func setMailEnv(t *testing.T, values map[envName]string) {
	t.Helper()
	for _, e := range append([]envName{envMailSMTPHost, envMailConsoleURL}, mailEnv...) {
		t.Setenv(string(e), values[e])
	}
}

func mailSetupFromEnv(t *testing.T) (*api.InvitationMail, http.Handler, error) {
	t.Helper()
	console, err := consoleURL()
	require.NoError(t, err)
	return mailSetup(nil, console, emailEvents{})
}

// whole is a configuration mailSetup takes; each refusal below is one
// change to it, and the configuration as it stands is the control.
func whole() map[envName]string {
	return map[envName]string{
		envMailSMTPHost:     "smtp.example.net",
		envMailSMTPUsername: "user",
		envMailSMTPPassword: "p",
		envMailFrom:         "garam <noreply@example.net>",
		envMailReplyTo:      "support@example.net",
		envMailConsoleURL:   "https://console.example.net",
	}
}

func TestMailSetup_IsOffWithoutAHostAndRefusesASettingWithoutOne(t *testing.T) {
	setMailEnv(t, nil)
	m, events, err := mailSetupFromEnv(t)
	require.NoError(t, err)
	assert.Nil(t, m, "no sender where no host is named")
	assert.Nil(t, events, "no event endpoint either")

	setMailEnv(t, map[envName]string{envMailEventTopics: "arn:aws:sns:ap-northeast-2:1:garam-mail"})
	_, _, err = mailSetupFromEnv(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), string(envMailEventTopics))
}

func TestConsoleURL_StandsWithoutMailAndIsAnOrigin(t *testing.T) {
	setMailEnv(t, map[envName]string{envMailConsoleURL: "https://console.example.net"})
	console, err := consoleURL()
	require.NoError(t, err)
	assert.Equal(t, "https://console.example.net", console.String())
	m, _, err := mailSetupFromEnv(t)
	require.NoError(t, err)
	assert.Nil(t, m, "no mail is sent for it")

	setMailEnv(t, map[envName]string{envMailConsoleURL: "console.example.net"})
	_, err = consoleURL()
	require.Error(t, err)
	assert.Contains(t, err.Error(), string(envMailConsoleURL))
}

func TestMailSetup_RefusesAHostWithoutAConsole(t *testing.T) {
	c := whole()
	setMailEnv(t, c)
	_, _, err := mailSetupFromEnv(t)
	require.NoError(t, err)

	c[envMailConsoleURL] = ""
	setMailEnv(t, c)
	_, _, err = mailSetupFromEnv(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), string(envMailConsoleURL))
}

func TestMailSetup_RefusesBothAPasswordAndItsFile(t *testing.T) {
	c := whole()
	setMailEnv(t, c)
	_, _, err := mailSetupFromEnv(t)
	require.NoError(t, err)

	c[envMailSMTPPasswordFile] = t.TempDir() + "/password"
	setMailEnv(t, c)
	_, _, err = mailSetupFromEnv(t)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not both set")
}

// The event endpoint is built only where topics are named.
func TestMailSetup_TakesAWholeConfiguration(t *testing.T) {
	c := whole()
	setMailEnv(t, c)

	m, events, err := mailSetupFromEnv(t)

	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, "https://console.example.net", m.Console.String())
	assert.Nil(t, events, "no topic named, so no endpoint")

	c[envMailEventTopics] = " arn:aws:sns:ap-northeast-2:1:garam-mail , "
	setMailEnv(t, c)

	_, events, err = mailSetupFromEnv(t)

	require.NoError(t, err)
	assert.NotNil(t, events)
}

func TestAPIHandler_ServesMailEventsOnlyWhereGiven(t *testing.T) {
	srv := api.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, api.Config{})
	events := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	post := func(h http.Handler) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mail/sns", strings.NewReader("{}")))
		return rec.Code
	}

	var out lines
	assert.Equal(t, http.StatusNoContent, post(recordingObservability(&out).apiHandler(srv, map[string]http.Handler{sns.Route: events})))
	assert.Equal(t, http.StatusNotFound, post(recordingObservability(&out).apiHandler(srv, nil)),
		"without events the path is not served")
}

// The events of bots' email have their route without garam's own mail.
func TestMailSetup_TakesTheEventsOfBotsEmailWithoutGaramsOwnMail(t *testing.T) {
	setMailEnv(t, nil)
	m, events, err := mailSetup(nil, nil, emailEvents{
		topics: []string{"arn:aws:sns:ap-northeast-2:1:garam-bots"},
		take:   func(context.Context, string) error { return nil },
	})
	require.NoError(t, err)
	assert.Nil(t, m)
	assert.NotNil(t, events)
}

func TestMailSetup_RefusesAFromThatIsNoAddress(t *testing.T) {
	t.Setenv(string(envMailSMTPHost), "smtp.example.com")
	t.Setenv(string(envMailFrom), "nobody")
	_, _, err := mailSetup(nil, nil, emailEvents{})
	assert.Error(t, err)
}

// Each of garam's own emails asks whose domain its From is on first: with
// no database to ask, none is handed to the SMTP server.
func TestMailSetup_AsksWhoseTheFromsDomainIsBeforeSending(t *testing.T) {
	setMailEnv(t, whole())
	console, err := consoleURL()
	require.NoError(t, err)
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none")
	require.NoError(t, err)
	pool.Close()

	m, _, err := mailSetup(pool, console, emailEvents{})
	require.NoError(t, err)

	err = m.Sender.Send(t.Context(), mail.Message{})
	assert.ErrorContains(t, err, "closed pool")
}
