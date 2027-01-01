package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/garamsh/garam-server/platform/internal/slackapp"
)

// SlackEventsRoute is where Slack sends the events of garam's own app, on
// the api's listener (ADR-0478 decision 2).
const SlackEventsRoute = "POST /slack/events"

// maxSlackEvent bounds what Slack sends at once.
const maxSlackEvent = 1 << 20

// SlackEventTaker takes a body Slack signed; a *slackapp.Service is one.
type SlackEventTaker interface {
	Headed(at, signature string, now time.Time) bool
	Signed(at, signature string, body []byte, now time.Time) bool
	Take(ctx context.Context, body []byte) (challenge string, err error)
}

// SlackEvents answers Slack's events. What Slack did not sign, now and for
// this app, is a 401 that does not say what was wrong with it, and a body is
// read only of a request whose headers may be Slack's. What was
// taken, and what garam has no use for, is a 200. What could not be kept in
// time is a 503, and Slack sends it again.
func SlackEvents(events SlackEventTaker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at, signature, now := r.Header.Get("X-Slack-Request-Timestamp"), r.Header.Get("X-Slack-Signature"), time.Now()
		if !events.Headed(at, signature, now) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSlackEvent))
		if err != nil || !events.Signed(at, signature, body, now) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		challenge, err := events.Take(r.Context(), body)
		switch {
		case errors.Is(err, slackapp.ErrNotForApp):
			w.WriteHeader(http.StatusUnauthorized)
		case err != nil:
			slog.ErrorContext(r.Context(), "slack event not taken", slog.String("error", err.Error()))
			w.WriteHeader(http.StatusServiceUnavailable)
		case challenge != "":
			writeJSON(w, http.StatusOK, map[string]string{"challenge": challenge})
		default:
			w.WriteHeader(http.StatusOK)
		}
	})
}
