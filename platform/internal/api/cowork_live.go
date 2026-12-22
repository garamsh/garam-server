package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
)

// liveKeepAlive is how often a live stream with nothing on it writes a
// comment, so a reader can tell it from a connection that is gone.
var liveKeepAlive = 15 * time.Second

// WithLive gives the server the Yjs state of the organizations' pages
// and canvases and the feed of the updates kept to it (ADR-0338). A
// server without them answers the live routes unavailable.
func (s *Server) WithLive(store document.LiveStore, feed document.LiveFeed) *Server {
	s.live = store
	s.liveFeed = feed
	return s
}

// liveCall is what a live route reads before it acts: the member or bot
// who may write the organization's documents.
func (s *Server) liveCall(r *http.Request, orgSlug apigen.Org, id string, action string) (*caller, error) {
	c, err := s.coworkBotCallOn(r, orgSlug, action, id)
	if err != nil {
		return nil, err
	}
	if s.live == nil || s.liveFeed == nil {
		return nil, errorx.New(errorx.KindUnavailable, "live editing is not configured")
	}
	return c, nil
}

// JoinCoworkLive answers a node's whole Yjs state and its revision.
func (s *Server) JoinCoworkLive(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.liveCall(r, orgSlug, id, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	sync, err := s.live.JoinLive(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkLiveSync{Update: sync.Update, Revision: sync.Revision})
}

// PushCoworkPageLive merges an editor's Yjs update into a page.
func (s *Server) PushCoworkPageLive(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.liveCall(r, orgSlug, id, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkLiveUpdate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if len(body.Update) == 0 {
		writeError(w, document.ErrLiveUpdate)
		return
	}
	pushed, err := s.live.PushLive(r.Context(), c.org, c.user.GRN.String(), id, body.Update)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, []document.Node{pushed.Node})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageLivePush{Page: pageToAPI(pushed.Node, a[pushed.Node.ID], true), Revision: pushed.Revision})
}

// CatchUpCoworkLive answers what a node holds that an editor's state
// vector does not.
func (s *Server) CatchUpCoworkLive(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.liveCall(r, orgSlug, id, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkLiveVector
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	sync, err := s.live.LiveSince(r.Context(), c.org, id, body.StateVector)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkLiveSync{Update: sync.Update, Revision: sync.Revision})
}

// StreamCoworkLive streams the updates kept to a node, for as long as
// the caller holds the response open. It replays nothing: an editor
// that was away reads what it missed through the catch-up.
func (s *Server) StreamCoworkLive(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.liveCall(r, orgSlug, id, org.ActionDocumentRead)
	if err == nil && !s.stillCalls(r, c) {
		err = errorx.New(errorx.KindUnauthenticated, "the caller is no longer accepted")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	// Following begins before the node is checked, so no update kept
	// between the check and the first read is missed.
	events, stop := s.liveFeed.Follow(r.Context(), id)
	defer stop()
	if err := s.live.CheckLive(r.Context(), c.org, id); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	keepAlive := time.NewTicker(liveKeepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, open := <-events:
			if !open {
				return
			}
			if err := writeLiveEvent(w, e); err != nil {
				return
			}
			flusher.Flush()
		case <-keepAlive.C:
			// What was allowed when the stream opened may not be now: the
			// share was taken, the page listed, the member suspended. A
			// stream that is no longer allowed is closed.
			if err := s.mayOn(r.WithContext(policydecision.AsProbe(r.Context())), c, id, org.ActionDocumentRead); err != nil {
				return
			}
			if !s.stillCalls(r, c) {
				return
			}
			if _, err := io.WriteString(w, keepAliveComment); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// stillCalls reports whether what the stream was opened with is still
// accepted as the same caller. A session is read again, so one signed out
// or run out ends its streams, and so is a bot's credential, which stops
// with the bot's registration, with the bot's switch and its owner's
// suspension beside it. A delegated token's proof is spent and
// cannot be asked again, so its three switches are: the bot is on, its
// owner is not suspended and the device that asked still stands.
func (s *Server) stillCalls(r *http.Request, c *caller) bool {
	if !c.user.OnBehalfOf.IsZero() {
		return s.issuer != nil && s.issuer.StillAccepted(r.Context(), c.user.OnBehalfOf, c.user.GRN,
			c.user.DelegationDevice, c.user.DelegationSession) == nil
	}
	again, err := s.actor(r)
	if err != nil || again.GRN != c.user.GRN {
		return false
	}
	if isRegisteredBot(again) && s.issuer != nil {
		_, err = s.issuer.OwnerOf(r.Context(), again.GRN)
	}
	return err == nil
}

// writeLiveEvent frames one update as a server-sent event whose id is
// its revision.
func writeLiveEvent(w io.Writer, e document.LiveEvent) error {
	data, err := json.Marshal(apigen.CoworkLiveEvent{Update: e.Update, Revision: e.Revision})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: update\ndata: %s\n\n", e.Revision, data)
	return err
}
