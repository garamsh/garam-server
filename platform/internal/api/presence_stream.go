package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// How much one caller may hold of the streams, so that one cannot keep
// the process's connections to itself, and how long one event may take to
// write: a peer that stops reading would otherwise hold its stream where
// what it may read is never asked again.
const (
	maxPresenceStreams    = 64
	maxPresenceStreamsOrg = 8
	presenceWriteTime     = 10 * time.Second
)

var errTooManyStreams = errorx.New(errorx.KindResourceExhausted, "too many presence streams are open; close one and open it again")

// presenceStream is how a followed organization's statuses reach a
// stream: the board that tells them, how often a line with nothing in
// it is written and how often what the caller may read is asked again.
type presenceStream struct {
	board   *presence.Board
	beat    time.Duration
	recheck time.Duration

	streams streamLimit
}

// streamLimit counts the streams one kind of route holds open.
type streamLimit struct {
	mu sync.Mutex
	// open counts the streams of each caller, and in those of each
	// organization.
	open  map[grn.GRN]int
	inOrg map[streamOf]int
}

func newStreamLimit() streamLimit {
	return streamLimit{open: map[grn.GRN]int{}, inOrg: map[streamOf]int{}}
}

type streamOf struct {
	who, org grn.GRN
}

// hold takes one of who's streams of org and answers what gives it back,
// false where they hold as many as they may, of it or of all.
func (p *streamLimit) hold(who, org grn.GRN) (func(), bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	of := streamOf{who: who, org: org}
	if p.open[who] >= maxPresenceStreams || p.inOrg[of] >= maxPresenceStreamsOrg {
		return nil, false
	}
	p.open[who]++
	p.inOrg[of]++
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.open[who]--; p.open[who] == 0 {
			delete(p.open, who)
		}
		if p.inOrg[of]--; p.inOrg[of] == 0 {
			delete(p.inOrg, of)
		}
	}, true
}

// WithPresenceStream gives the server what streamPresence follows. A
// server without it answers that route unavailable.
func (s *Server) WithPresenceStream(board *presence.Board, beat, recheck time.Duration) *Server {
	s.presenceStream = &presenceStream{board: board, beat: beat, recheck: recheck, streams: newStreamLimit()}
	return s
}

// streamCaller is presenceCall of the stream, which answers an
// organization the caller is not in as one that does not exist.
func (s *Server) streamCaller(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		return nil, errorx.New(errorx.KindNotFound, "no such organization")
	}
	if err != nil {
		return nil, err
	}
	return c, s.authorize(r, c.org, c.user, org.ActionPresenceRead)
}

// StreamPresence sends the organization's statuses and then what
// changes of them, for as long as the caller holds the response open.
func (s *Server) StreamPresence(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.streamCaller(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.presenceStream == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "presence is not configured"))
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	release, ok := s.presenceStream.streams.hold(c.user.GRN, c.org)
	if !ok {
		writeError(w, errTooManyStreams)
		return
	}
	defer release()
	told, stop := s.presenceStream.board.Watch(c.org)
	defer stop()
	var latest []presence.Entry
	select {
	case <-r.Context().Done():
		return
	case entries, open := <-told:
		if !open {
			writeError(w, errorx.New(errorx.KindUnavailable, "presence cannot be read"))
			return
		}
		latest = entries
	}
	sight := s.sightOf(c)
	shown, err := sight.view(r, latest, true)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := openEventStream(w)
	if err != nil {
		return
	}
	if err := out.event("list", apigen.PresenceList{Entries: shown}); err != nil {
		return
	}

	beat := time.NewTicker(s.presenceStream.beat)
	defer beat.Stop()
	recheck := time.NewTicker(s.presenceStream.recheck)
	defer recheck.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case entries, open := <-told:
			if !open {
				return
			}
			latest = entries
		case <-recheck.C:
			// What was allowed when the stream opened may not be now.
			if !s.stillCalls(r, c) {
				return
			}
			// Asked as a probe: an open stream asks again every minute,
			// and each asking is not a new attempt to record.
			if c, err = s.streamCaller(r.WithContext(policydecision.AsProbe(r.Context())), orgSlug); err != nil {
				return
			}
			sight = s.sightOf(c)
		case <-beat.C:
			if err := out.send(keepAliveComment); err != nil {
				return
			}
			continue
		}
		// An error ends the stream, so that nobody goes on being told
		// what can no longer be decided.
		next, err := sight.view(r, latest, true)
		if err != nil {
			return
		}
		change := presenceChange(shown, next)
		shown = next
		if len(change.Entries) == 0 && len(change.Gone) == 0 {
			continue
		}
		if err := out.event("change", change); err != nil {
			return
		}
	}
}

// presenceChange is what to send to a caller shown before so that it
// shows next. Hearing a participant again changes nothing by itself.
func presenceChange(before, next []apigen.PresenceEntry) apigen.PresenceChange {
	change := apigen.PresenceChange{Entries: []apigen.PresenceEntry{}, Gone: []string{}}
	old := make(map[string]apigen.PresenceEntry, len(before))
	for _, e := range before {
		old[e.Who] = e
	}
	for _, e := range next {
		was, shown := old[e.Who]
		delete(old, e.Who)
		if !shown || !sameEntry(was, e) {
			change.Entries = append(change.Entries, e)
		}
	}
	for who := range old {
		change.Gone = append(change.Gone, who)
	}
	slices.Sort(change.Gone)
	return change
}

func sameEntry(a, b apigen.PresenceEntry) bool {
	sinceSame := a.Since == nil && b.Since == nil || a.Since != nil && b.Since != nil && a.Since.Equal(*b.Since)
	workSame := a.Work == nil && b.Work == nil || a.Work != nil && b.Work != nil && *a.Work == *b.Work
	return a.Status == b.Status && sinceSame && workSame
}

// openEventStream answers 200 with an event stream and writes a line at
// once. The console's proxy sends a response's headers with its first
// bytes and ends one that is silent for 30 seconds, so a stream says
// something as it opens and again well within that.
func openEventStream(w http.ResponseWriter) (eventWriter, error) {
	w.Header().Set("Content-Type", "text/event-stream")
	// The console's proxy compresses what it may, and holds a compressed
	// stream back until it ends.
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.WriteHeader(http.StatusOK)
	out := eventWriter{w: w, control: http.NewResponseController(w)}
	return out, out.send(keepAliveComment)
}

// eventWriter writes a stream's events, each within presenceWriteTime.
type eventWriter struct {
	w       io.Writer
	control *http.ResponseController
}

func (e eventWriter) event(name string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return e.send(fmt.Sprintf("event: %s\ndata: %s\n\n", name, body))
}

// send writes text and flushes it. The deadline is lifted again, since a
// stream that is quiet is not a peer that stopped reading.
func (e eventWriter) send(text string) error {
	if err := e.control.SetWriteDeadline(time.Now().Add(presenceWriteTime)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := io.WriteString(e.w, text); err != nil {
		return err
	}
	if err := e.control.Flush(); err != nil {
		return err
	}
	if err := e.control.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}
