package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
)

// Internal: mailSetup and apiHandler are the composition root's, and no
// exported surface reaches them without starting a server.

func setMailEnv(t *testing.T, values map[envName]string) {
	t.Helper()
	for _, e := range append([]envName{envMailSMTPHost}, mailEnv...) {
		t.Setenv(string(e), values[e])
	}
}

func TestMailSetup_IsOffWithoutAHost(t *testing.T) {
	setMailEnv(t, nil)

	m, events, err := mailSetup(nil)

	require.NoError(t, err)
	assert.Nil(t, m, "no sender where no host is named")
	assert.Nil(t, events, "no event endpoint either")
}

func TestMailSetup_RefusesAMailSettingWithoutAHost(t *testing.T) {
	setMailEnv(t, map[envName]string{envMailEventTopics: "arn:aws:sns:ap-northeast-2:1:garam-mail"})

	_, _, err := mailSetup(nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), string(envMailEventTopics))
}

func TestMailSetup_RefusesAHostWithoutAConsole(t *testing.T) {
	setMailEnv(t, map[envName]string{
		envMailSMTPHost: "smtp.example.net",
		envMailFrom:     "garam <noreply@example.net>",
	})

	_, _, err := mailSetup(nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), string(envMailConsoleURL))
}

func TestMailSetup_RefusesBothAPasswordAndItsFile(t *testing.T) {
	setMailEnv(t, map[envName]string{
		envMailSMTPHost:         "smtp.example.net",
		envMailSMTPUsername:     "user",
		envMailSMTPPassword:     "p",
		envMailSMTPPasswordFile: t.TempDir() + "/password",
		envMailFrom:             "garam <noreply@example.net>",
		envMailConsoleURL:       "https://console.example.net",
	})

	_, _, err := mailSetup(nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "not both set")
}

// The control for the refusals above: a whole configuration is taken,
// and the event endpoint is built only where topics are named.
func TestMailSetup_TakesAWholeConfiguration(t *testing.T) {
	whole := map[envName]string{
		envMailSMTPHost:     "smtp.example.net",
		envMailSMTPUsername: "user",
		envMailSMTPPassword: "p",
		envMailFrom:         "garam <noreply@example.net>",
		envMailReplyTo:      "support@example.net",
		envMailConsoleURL:   "https://console.example.net",
	}
	setMailEnv(t, whole)

	m, events, err := mailSetup(nil)

	require.NoError(t, err)
	require.NotNil(t, m)
	assert.Equal(t, "https://console.example.net", m.Console.String())
	assert.Nil(t, events, "no topic named, so no endpoint")

	whole[envMailEventTopics] = " arn:aws:sns:ap-northeast-2:1:garam-mail , "
	setMailEnv(t, whole)

	_, events, err = mailSetup(nil)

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
	assert.Equal(t, http.StatusNoContent, post(recordingObservability(&out).apiHandler(srv, events)))
	assert.Equal(t, http.StatusNotFound, post(recordingObservability(&out).apiHandler(srv, nil)),
		"without events the path is not served")
}
