package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/lapsing"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
)

// liveKeepAlive is how often a live stream with nothing on it writes a
// comment, so a reader can tell it from a connection that is gone.
var liveKeepAlive = 15 * time.Second

// liveRecheck is the longest a live stream of a node goes without asking
// whether its reader may still read it. It is what closes the page on
// the screen of a reader who lost it, which no event tells of.
var liveRecheck = 5 * time.Second

// liveAnswerHeld is how long a live stream or a cursor's sender goes on
// an answer about what it may do.
var liveAnswerHeld = time.Second

// WithLive gives the server the Yjs state of the organizations' pages
// and canvases and the feed of the updates kept to it (ADR-0338). A
// server without them answers the live routes unavailable.
func (s *Server) WithLive(store document.LiveStore, feed document.LiveFeed) *Server {
	s.live = store
	s.liveFeed = feed
	s.cursorSent = lapsing.New[int](time.Second, cursorKeys, nil)
	s.cursorMay = lapsing.New[cursorAnswer](liveAnswerHeld, cursorKeys, nil)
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
	told, err := s.tellsOf(r, c.user, pushed.Node.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		writeJSON(w, http.StatusOK, apigen.CoworkPageLivePush{Page: said{}.page(pushed.Node), Revision: pushed.Revision})
		return
	}
	a, err := s.accessOn(r, c, pushed.Node)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageLivePush{Page: pageToAPI(pushed.Node, a, true), Revision: pushed.Revision})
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

// StreamCoworkLive streams what happens to a node, for as long as the
// caller holds the response open: the updates kept to it, the blocks
// bots are writing, and the changes of its fields and of the pages
// under it. It replays nothing: an editor that was away reads what it
// missed through the catch-up.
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
	writing, err := s.live.Writing(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := openEventStream(w); err != nil {
		return
	}
	for _, m := range writing {
		if err := writeLiveEvent(w, document.LiveEvent{Writing: &m}); err != nil {
			return
		}
	}
	flusher.Flush()

	// What was allowed when the stream opened may not be now: the share
	// was taken, the page listed, the member suspended.
	mayRead := func(page string) bool {
		return s.mayOn(r.WithContext(policydecision.AsProbe(r.Context())), c, page, org.ActionDocumentRead) == nil
	}
	// Whether the stream may still be written to, asked again before an
	// event once the last answer is older than liveAnswerHeld, so one
	// that lost the page is sent nothing more (ADR-0428 decision 4). An
	// answer that cannot be had closes it too.
	asked := time.Now()
	allowed := func() bool {
		if time.Since(asked) < liveAnswerHeld {
			return true
		}
		asked = time.Now()
		return mayRead(id) && s.stillCalls(r, c) && s.requireCowork(r.Context(), c.org) == nil
	}
	keepAlive := time.NewTicker(liveKeepAlive)
	defer keepAlive.Stop()
	recheck := time.NewTicker(liveRecheck)
	defer recheck.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, open := <-events:
			if !open {
				return
			}
			if !allowed() {
				return
			}
			if e.Caret != nil && !c.user.InPerson() {
				// A place is told to a person's own screen alone.
				continue
			}
			if e.Page != nil && !sameID(e.Page.ID, id) && !mayRead(e.Page.ID) {
				// A page under it the caller may not read is not told of.
				continue
			}
			if err := writeLiveEvent(w, e); err != nil {
				return
			}
			flusher.Flush()
		case <-recheck.C:
			asked = time.Now()
			if !mayRead(id) || !s.stillCalls(r, c) || s.requireCowork(r.Context(), c.org) != nil {
				return
			}
		case <-keepAlive.C:
			// A stream that is no longer allowed is closed.
			asked = time.Now()
			if !mayRead(id) || !s.stillCalls(r, c) || s.requireCowork(r.Context(), c.org) != nil {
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
// with the bot's registration, its switch off or its owner's
// suspension. A delegated token's proof is spent and
// cannot be asked again, so its three switches are: the bot is on, its
// owner is not suspended and the device that asked still stands, with
// the key it proved itself by. The bot's run is read with them.
func (s *Server) stillCalls(r *http.Request, c *caller) bool {
	if !c.user.OnBehalfOf.IsZero() {
		return s.issuer != nil && s.issuer.StillAccepted(r.Context(), identity.Accepted{
			Owner: c.user.OnBehalfOf, Bot: c.user.GRN, ClientID: c.user.DelegationDevice,
			SessionID: c.user.DelegationSession, IssuedAt: c.user.DelegationIssuedAt,
			BotRun: c.user.BotRun}) == nil
	}
	again, err := s.actor(r)
	return err == nil && again.GRN == c.user.GRN
}

// sameID says whether two spellings name one page.
func sameID(a, b string) bool {
	x, errA := uuid.Parse(a)
	y, errB := uuid.Parse(b)
	return errA == nil && errB == nil && x == y
}

// liveWriting is the data of a `writing` event: the blocks a bot is
// writing, and until when. It carries none of their text.
type liveWriting struct {
	By     string    `json:"by"`
	Blocks []string  `json:"blocks"`
	Until  time.Time `json:"until"`
}

// livePage is the data of a `page` event: a page whose fields or place
// changed, the one streamed or one under it, and its version now.
type livePage struct {
	Page    string `json:"page"`
	Version int    `json:"version"`
}

// writeLiveEvent frames what happened as a server-sent event. An
// update's id is its revision; the others have none, since a reader
// that missed one reads the page again.
func writeLiveEvent(w io.Writer, e document.LiveEvent) error {
	name, id := "update", fmt.Sprintf("id: %d\n", e.Revision)
	var what any = apigen.CoworkLiveEvent{Update: e.Update, Revision: e.Revision}
	switch {
	case e.Writing != nil:
		name, id = "writing", ""
		what = liveWriting{By: e.Writing.By, Blocks: e.Writing.Blocks, Until: e.Writing.Until}
	case e.Page != nil:
		name, id = "page", ""
		what = livePage{Page: e.Page.ID, Version: e.Page.Version}
	case e.Caret != nil:
		name, id = "cursor", ""
		what = cursorToAPI(*e.Caret)
	}
	data, err := json.Marshal(what)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%sevent: %s\ndata: %s\n\n", id, name, data)
	return err
}
