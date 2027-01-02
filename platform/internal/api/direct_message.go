package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var errNoDirectMessages = errorx.New(errorx.KindUnavailable, "direct messages are not configured")

// WithDirectMessages sets where the messages two of an organization send
// each other are kept. A server without it answers those routes
// unavailable.
func (s *Server) WithDirectMessages(store directmessage.Store) *Server {
	s.directMessages = store
	return s
}

// directCall is a member who sends or reads their own messages.
func (s *Server) directCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if s.directMessages == nil {
		return nil, errNoDirectMessages
	}
	c, err := s.reachingCaller(r, orgSlug, u)
	if err != nil {
		return nil, err
	}
	// A suspended member reads nothing of the organization either
	// (ADR-0366 decision 2).
	m, err := s.orgs.GetMember(r.Context(), c.org, c.user.GRN)
	if err != nil {
		return nil, err
	}
	if m.SuspendedAt != nil {
		return nil, errSuspendedReader
	}
	return c, nil
}

var errSuspendedReader = errorx.New(errorx.KindPermissionDenied, "your access to this organization is suspended")

// personAt is the person at address, and ErrNotFound where it is no
// person's: one answer for whoever cannot be told of.
func personAt(address string) (grn.GRN, error) {
	g, err := grn.Parse(address)
	if err != nil || g.Organization != grn.RootOwner || g.ServiceType != user.ServiceType || g.Validate() != nil {
		return grn.GRN{}, directmessage.ErrNotFound
	}
	return g, nil
}

// SendDirectMessage sends one message to one person of the organization
// (garam ADR-0498).
func (s *Server) SendDirectMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	sent, err := s.sendDirect(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, directToAPI(sent))
}

func (s *Server) sendDirect(r *http.Request, orgSlug apigen.Org) (directmessage.Message, error) {
	var none directmessage.Message
	c, err := s.directCall(r, orgSlug)
	if err != nil {
		return none, err
	}
	if err := s.authorize(r, c.org, c.user, message.ActionSend); err != nil {
		return none, err
	}
	var req apigen.DirectMessageDraft
	if err := decodeJSON(r, &req); err != nil {
		return none, err
	}
	to, err := personAt(req.To)
	if err != nil {
		return none, err
	}
	d := directmessage.Draft{RequestID: req.RequestId, From: c.user.GRN, To: to, Body: req.Body}
	if err := d.Validate(); err != nil {
		return none, err
	}
	return s.directMessages.Send(audit.OnBehalfOf(r.Context(), c.user.OnBehalfOf), c.org, d)
}

// ListDirectMessages answers the caller's messages with one person. No
// parameter names two others, so nobody is answered a conversation that
// is not theirs.
func (s *Server) ListDirectMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListDirectMessagesParams) {
	out, err := s.listDirect(r, orgSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listDirect(r *http.Request, orgSlug apigen.Org, params apigen.ListDirectMessagesParams) (apigen.DirectMessageList, error) {
	var none apigen.DirectMessageList
	c, err := s.directCall(r, orgSlug)
	if err != nil {
		return none, err
	}
	who, err := personAt(params.With)
	if err != nil || who == c.user.GRN {
		return none, directmessage.ErrNotFound
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, directmessage.MaxPage)
	if err != nil {
		return none, err
	}
	other, err := s.directMessages.Other(r.Context(), c.org, c.user.GRN, who)
	if err != nil {
		return none, err
	}
	canSend := false
	if other.Reachable() {
		// A question nobody acts on, so a refusal is no attempt.
		if canSend, err = s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, message.ActionSend); err != nil {
			return none, err
		}
	}
	if !canSend && !other.Exchanged {
		return none, directmessage.ErrNotFound
	}
	found, err := s.directMessages.Conversation(r.Context(), c.org, c.user.GRN, who, page.Filter())
	if err != nil {
		return none, err
	}
	found, next := listfilter.Cut(found, page, func(m directmessage.Message) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	out := apigen.DirectMessageList{
		Messages:      make([]apigen.DirectMessage, len(found)),
		With:          apigen.DirectMessageCounterpart{Id: who.String(), Kind: apigen.DirectMessageWithPerson, Deleted: other.Deleted},
		CanSend:       canSend,
		NextPageToken: next,
	}
	if !other.Deleted {
		out.With.Name = given(other.Name)
	}
	// A page is read oldest first.
	for i, m := range found {
		out.Messages[len(found)-1-i] = directToAPI(m)
	}
	return out, nil
}

func directToAPI(m directmessage.Message) apigen.DirectMessage {
	return apigen.DirectMessage{Id: m.ID, From: m.From, To: m.To, Body: m.Body, Outside: m.Outside, CreatedAt: m.CreatedAt}
}
