package api

import (
	"crypto/sha256"
	"net/http"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/lapsing"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// What a second takes of one connection's places and of one
	// person's, in this process.
	cursorsAConnection = 5
	cursorsAPerson     = 20
	// cursorKeys bounds the people and connections counted at once.
	cursorKeys = 10_000
	// cursorPlaceMost is the longest place taken, in bytes.
	cursorPlaceMost = 200
	// cursorColors is how many colours a screen tells people apart by.
	cursorColors = 6
)

// cursorScreens is the space the ID of one person's screen is made in.
var cursorScreens = uuid.MustParse("5b0d6f0c-2a5e-4c0e-9a53-2f3d8e0b7c41")

// cursorAnswer is whether a person may send their place on a node, and
// the name they are called where they may.
type cursorAnswer struct {
	refused error
	name    string
}

// PutCoworkCursor passes where a person is in a page or a canvas to the
// node's live streams and keeps it nowhere (ADR-0428).
func (s *Server) PutCoworkCursor(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	if err := s.putCursor(r, orgSlug, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) putCursor(r *http.Request, orgSlug apigen.Org, id string) error {
	if s.live == nil || s.liveFeed == nil {
		return errorx.New(errorx.KindUnavailable, "live editing is not configured")
	}
	// A bot's credential and a delegated token are no session.
	c, err := s.coworkIn(r, orgSlug, s.currentUser)
	if err != nil {
		return err
	}
	// The name and the colour are the signed-in person's, so nothing
	// acting for one says where they are.
	if !c.user.InPerson() {
		return errorx.New(errorx.KindPermissionDenied, "only a person's own session says where they are")
	}
	person := c.user.GRN.String()
	if !lapsing.Take(s.cursorSent, person, cursorsAPerson) {
		return &operator.Exceeded{RetryAfter: time.Second}
	}
	var body apigen.CoworkCursor
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	var at []byte
	if body.At != nil {
		at = *body.At
	}
	if body.Connection == uuid.Nil || len(at) > cursorPlaceMost {
		return errorx.New(errorx.KindInvalidArgument, "a connection ID and a place of 200 bytes at most are taken")
	}
	if !lapsing.Take(s.cursorSent, person+" "+body.Connection.String(), cursorsAConnection) {
		return &operator.Exceeded{RetryAfter: time.Second}
	}
	node, err := uuid.Parse(id)
	if err != nil {
		return document.ErrUnknownNode
	}
	answer, err := s.mayPlace(r, c, node.String())
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(person))
	return s.liveFeed.AnnounceCaret(r.Context(), node.String(), document.Caret{
		Connection: uuid.NewSHA1(cursorScreens, []byte(person+" "+body.Connection.String())).String(),
		Person:     person,
		Name:       answer.name,
		Color:      int(digest[0]) % cursorColors,
		At:         at,
	})
}

// mayPlace refuses unless the caller may edit the node, and answers the
// name they are called, going on one answer for liveAnswerHeld. It asks
// as a probe: a moving cursor records no decisions.
func (s *Server) mayPlace(r *http.Request, c *caller, node string) (cursorAnswer, error) {
	key := c.user.GRN.String() + " " + c.org.String() + " " + node
	if held, ok := s.cursorMay.Get(key); ok {
		return held, held.refused
	}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	err := s.mayOn(probe, c, node, org.ActionDocumentWrite)
	if err == nil {
		err = s.live.CheckLive(r.Context(), c.org, node)
	}
	var answer cursorAnswer
	if err == nil {
		names, nameErr := s.cowork.Names(r.Context(), []string{c.user.GRN.String()})
		if nameErr != nil {
			return answer, nameErr
		}
		answer.name = names[c.user.GRN.String()]
	}
	// What could not be answered is asked again.
	switch errorx.KindOf(err) {
	case errorx.KindUnavailable, errorx.KindInternal:
		if err != nil {
			return answer, err
		}
	}
	answer.refused = err
	s.cursorMay.Put(key, answer)
	return answer, err
}

// cursorToAPI is the data of a `cursor` event.
func cursorToAPI(c document.Caret) apigen.CoworkLiveCursor {
	out := apigen.CoworkLiveCursor{Connection: c.Connection, Person: c.Person, Name: c.Name, Color: c.Color}
	if len(c.At) > 0 {
		out.At = &c.At
	}
	return out
}
