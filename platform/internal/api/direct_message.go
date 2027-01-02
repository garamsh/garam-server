package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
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

// ListMyDirectMessageRecipients answers whom the caller may send a
// message, in every organization (garam ADR-0498 decision 7).
func (s *Server) ListMyDirectMessageRecipients(w http.ResponseWriter, r *http.Request, params apigen.ListMyDirectMessageRecipientsParams) {
	out, err := s.myRecipients(r, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// maxNamed is the most characters a search of the recipients holds.
const maxNamed = 100

var errNamed = errorx.New(errorx.KindInvalidArgument, "q is at most 100 characters")

func (s *Server) myRecipients(r *http.Request, params apigen.ListMyDirectMessageRecipientsParams) (apigen.DirectMessageRecipientList, error) {
	var out apigen.DirectMessageRecipientList
	u, err := s.currentUser(r)
	if err != nil {
		return out, err
	}
	if s.directMessages == nil || s.contacts == nil {
		return out, errNoDirectMessages
	}
	named := ""
	if params.Q != nil {
		named = *params.Q
	}
	if utf8.RuneCountInString(named) > maxNamed {
		return out, errNamed
	}
	page, err := listfilter.ParsePage(params.PageSize, nil, listfilter.MaxPageSize)
	if err != nil {
		return out, err
	}
	at, err := placesOf(params.PageToken)
	if err != nil {
		return out, err
	}
	// A search by name is bounded as one of the contacts is, once for
	// however many organizations it reads.
	if named != "" && s.contactSearches != nil {
		if err := s.contactSearches.Check(u.GRN.String()); err != nil {
			return out, err
		}
	}
	for _, c := range at.held {
		if _, err := recipientPlaceOf(c); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, u.GRN, params.OnlyOrg, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, params.OnlyOrg != nil, func(r *http.Request, o ownOrg) ([]listedRecipient, error) {
		q := contact.Recipients{Named: named, Limit: page.Size + 1}
		if from := at.after(o.grn.String()); !from.IsZero() {
			after, err := recipientPlaceOf(from)
			if err != nil {
				return nil, err
			}
			q.After = &after
		}
		return s.recipientsIn(r, &caller{org: o.grn, user: u}, o, q)
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = *read.orgs
	taken, next := mergeParts(read.values, page.Size, at,
		func(a, b listedRecipient) int { return a.found.Place().Compare(b.found.Place()) },
		func(e listedRecipient) listfilter.Cursor { return recipientCursor(e.found.Place()) })
	out.Recipients, out.NextPageToken = directRecipientsToAPI(r.Context(), taken), next
	return out, nil
}

// listedRecipient is one read of an organization, before what else may
// be told of it is read.
type listedRecipient struct {
	org   ownOrg
	from  *contact.Reachable
	found contact.Recipient
}

// recipientsIn reads whom c may write to in one organization.
func (s *Server) recipientsIn(r *http.Request, c *caller, org ownOrg, q contact.Recipients) ([]listedRecipient, error) {
	ctx := r.Context()
	latest, err := s.directMessages.Latest(ctx, c.org, c.user.GRN)
	if err != nil {
		return nil, err
	}
	q.Latest = latest
	found, err := s.contacts.Recipients(ctx, c.org, s.contactCaller(c), q)
	if err != nil {
		return nil, err
	}
	out := make([]listedRecipient, len(found.Recipients))
	for i, f := range found.Recipients {
		out[i] = listedRecipient{org: org, from: &found, found: f}
	}
	return out, nil
}

// directRecipientsToAPI answers the recipients of a page, with their teams
// where two of an organization look alike. One organization whose teams
// cannot be read is answered without them.
func directRecipientsToAPI(ctx context.Context, page []listedRecipient) []apigen.DirectMessageRecipient {
	of := map[*contact.Reachable][]int{}
	for i, one := range page {
		of[one.from] = append(of[one.from], i)
	}
	for from, at := range of {
		some := make([]contact.Recipient, len(at))
		for i, j := range at {
			some[i] = page[j].found
		}
		if err := from.Detail(ctx, some); err != nil {
			slog.WarnContext(ctx, "recipients answered without their teams",
				slog.String("org", page[at[0]].org.grn.Identifier), slog.Any("err", err))
			continue
		}
		for i, j := range at {
			page[j].found = some[i]
		}
	}
	out := make([]apigen.DirectMessageRecipient, len(page))
	for i, one := range page {
		f := one.found
		e := apigen.DirectMessageRecipient{
			Org: one.org.grn.Identifier, OrgName: one.org.name, Id: f.ID, Name: given(f.Name),
			Kind: apigen.DirectMessageRecipientKind(f.Kind), Look: lookToAPI(f.Look),
		}
		if !f.LastAt.IsZero() {
			e.LastAt = &page[i].found.LastAt
		}
		if f.Alike && len(f.Teams) > 0 {
			teams := make([]apigen.ContactGroup, len(f.Teams))
			for j, t := range f.Teams {
				teams[j] = apigen.ContactGroup{Id: t.ID, Name: t.Name, Path: t.Path}
			}
			e.Teams = &teams
		}
		out[i] = e
	}
	return out
}

// personPrefix begins the address of a person, which a page token leaves
// off so that it stays short.
const personPrefix = "grn:root/iam/user/"

// recipientCursor is p as a page token keeps it: the time and the
// address. The name is read again from the entry.
func recipientCursor(p contact.Place) listfilter.Cursor {
	at := ""
	if !p.At.IsZero() {
		at = p.At.UTC().Format(time.RFC3339Nano)
	}
	return listfilter.Cursor{Key: at, ID: strings.TrimPrefix(p.ID, personPrefix)}
}

func recipientPlaceOf(c listfilter.Cursor) (contact.Place, error) {
	if c.ID == "" {
		return contact.Place{}, listfilter.ErrToken
	}
	p := contact.Place{ID: c.ID}
	if !strings.HasPrefix(p.ID, "grn:") {
		p.ID = personPrefix + p.ID
	}
	if c.Key != "" {
		var err error
		if p.At, err = time.Parse(time.RFC3339Nano, c.Key); err != nil {
			return contact.Place{}, listfilter.ErrToken
		}
	}
	return p, nil
}
