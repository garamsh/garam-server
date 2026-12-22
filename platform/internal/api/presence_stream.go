package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam/lib/errorx"
)

// presenceStream is how a followed organization's statuses reach a
// stream: the board that tells them, how often a line with nothing in
// it is written and how often what the caller may read is asked again.
type presenceStream struct {
	board   *presence.Board
	beat    time.Duration
	recheck time.Duration
}

// WithPresenceStream gives the server what streamPresence follows. A
// server without it answers that route unavailable.
func (s *Server) WithPresenceStream(board *presence.Board, beat, recheck time.Duration) *Server {
	s.presenceStream = &presenceStream{board: board, beat: beat, recheck: recheck}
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
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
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
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if err := writePresenceEvent(w, "list", apigen.PresenceList{Entries: shown}); err != nil {
		return
	}
	flusher.Flush()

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
			if c, err = s.streamCaller(r, orgSlug); err != nil {
				return
			}
			sight = s.sightOf(c)
		case <-beat.C:
			if _, err := io.WriteString(w, keepAliveComment); err != nil {
				return
			}
			flusher.Flush()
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
		if err := writePresenceEvent(w, "change", change); err != nil {
			return
		}
		flusher.Flush()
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

func writePresenceEvent(w io.Writer, event string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body)
	return err
}
