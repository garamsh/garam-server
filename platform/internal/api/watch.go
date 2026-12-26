package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/errorx"
)

// watchCloseTimeout bounds dropping a watch's lease once the stream it
// belonged to is over. The lease lapses on its own, so this waits for
// the tidy answer rather than on it.
const watchCloseTimeout = 5 * time.Second

// keepAliveComment is what a live stream with nothing on it carries. A
// server-sent comment reaches no listener in the browser, so it says the
// connection is there without saying the bot spoke.
const keepAliveComment = ": keepalive\n\n"

// WatchBot streams what the bot is saying to the caller, for as long
// as the caller holds the response open (ADR-0022). Requires
// `iam:bot.watch`, which is granted separately from reading a bot.
// The stream replays nothing and is best effort, so nothing in it may
// be read as a record of what the bot did.
func (s *Server) WatchBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g := botGRN(orgSlug, botSlug)
	if err := s.authorizeOn(r, orgGRN(orgSlug), g, u, org.ActionBotWatch); err != nil {
		writeError(w, err)
		return
	}
	// A bot no operator has reported does not answer here. A stream on
	// a GRN nothing holds would be silence, and silence on this stream is
	// what a bot that has said nothing looks like.
	if _, err := s.bots.Get(r.Context(), g); err != nil {
		writeError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	sub, err := s.watches.Watch(r.Context(), g)
	if err != nil {
		writeError(w, err)
		return
	}
	defer closeWatch(r, sub)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// The response reaches the caller before the bot says anything, so
	// a reader knows it is connected rather than waiting to find out.
	flusher.Flush()

	// What was allowed when the stream opened may not be now: the person
	// signed out, was suspended or lost the watch.
	mayWatch := func() bool {
		return s.stillCalls(r, &caller{user: u}) &&
			s.authorizeOn(r.WithContext(policydecision.AsProbe(r.Context())), orgGRN(orgSlug), g, u, org.ActionBotWatch) == nil
	}
	recheck := time.NewTicker(liveKeepAlive)
	defer recheck.Stop()
	keepAlive := time.NewTicker(sub.KeepAlive())
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-sub.Events():
			if !open {
				return
			}
			if err := writeEvent(w, event); err != nil {
				return
			}
			flusher.Flush()
		case <-recheck.C:
			if !mayWatch() {
				return
			}
		case <-keepAlive.C:
			// One tick proves both halves: the lease that has this stream
			// counted, and the connection that still takes bytes. A lease
			// that cannot be carried forward ends the stream — one nothing
			// forwards to shows a working bot as a quiet one.
			if err := sub.Refresh(r.Context()); err != nil {
				slog.WarnContext(r.Context(), "watch not refreshed",
					slog.String("bot", g.String()),
					slog.String("error", err.Error()))
				return
			}
			if _, err := io.WriteString(w, keepAliveComment); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// closeWatch ends the watch and drops its lease. The request's context
// is done by the time a stream is over, so the deletion gets one of its
// own; a lease this leaves behind lapses on its own, which is why a
// failure is reported rather than retried.
func closeWatch(r *http.Request, sub *watch.Subscription) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), watchCloseTimeout)
	defer cancel()
	if err := sub.Close(ctx); err != nil {
		slog.WarnContext(ctx, "watch not closed", slog.String("error", err.Error()))
	}
}

// writeEvent frames one event as a server-sent event: the platform's
// name for it, then the event itself.
//
// A body spanning lines is written as one data line per line, because
// the framing is line based — a newline written into one would end the
// event where the bot did not, and the rest of what it said would
// arrive as a field name nothing reads.
func writeEvent(w io.Writer, e watch.Event) error {
	var framed strings.Builder
	framed.WriteString("event: " + e.Kind() + "\n")
	for _, line := range strings.Split(lineEndings.Replace(e.Body()), "\n") {
		framed.WriteString("data: " + line + "\n")
	}
	framed.WriteString("\n")
	_, err := io.WriteString(w, framed.String())
	return err
}

// lineEndings normalizes what a platform may end a line with to the one
// the framing splits on.
var lineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")
