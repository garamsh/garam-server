package api

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var errNoDirectMessages = errorx.New(errorx.KindUnavailable, "direct messages are not configured")

// botType is the type of a bot's address, and seatType of a seat's.
const (
	botType  = "bot"
	seatType = "seat"
)

// WithDirectMessages sets where the messages two of an organization send
// each other are kept. A server without it answers those routes
// unavailable, as does one without the bots and contacts they reach.
func (s *Server) WithDirectMessages(store directmessage.Store) *Server {
	s.directMessages = store
	return s
}

func (s *Server) directConfigured() error {
	if s.directMessages == nil || s.registrations == nil || s.seats == nil || s.contacts == nil {
		return errNoDirectMessages
	}
	return nil
}

// directCall is a person who reads their own messages.
func (s *Server) directCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if err := s.directConfigured(); err != nil {
		return nil, err
	}
	c, err := s.reachingCaller(r, orgSlug, u)
	if err != nil {
		return nil, err
	}
	return c, s.notSuspended(r.Context(), c)
}

// notSuspended refuses a member whose access is suspended, who reads
// nothing of the organization either (ADR-0366 decision 2).
func (s *Server) notSuspended(ctx context.Context, c *caller) error {
	m, err := s.orgs.GetMember(ctx, c.org, c.user.GRN)
	if err != nil {
		return err
	}
	if m.SuspendedAt != nil {
		return errSuspendedReader
	}
	return nil
}

var errSuspendedReader = errorx.New(errorx.KindPermissionDenied, "your access to this organization is suspended")

// recipientAt is the person or bot address at address in org, and
// ErrNotFound where it can be none: one answer for whoever cannot be
// told of.
func recipientAt(orgGRN grn.GRN, address string) (grn.GRN, error) {
	g, err := grn.Parse(address)
	if err != nil || g.Validate() != nil || g.String() != address {
		return grn.GRN{}, directmessage.ErrNotFound
	}
	person := g.Organization == grn.RootOwner && g.ServiceType == user.ServiceType
	bot := g.Organization == orgGRN.Identifier && (g.ServiceType == botType || g.ServiceType == seatType)
	if !person && !bot {
		return grn.GRN{}, directmessage.ErrNotFound
	}
	return g, nil
}

// mailNames are the names the mail of the bot at address is kept under:
// of a seat its own and that of the bot registered to it.
func mailNames(address grn.GRN) []grn.GRN {
	if address.ServiceType != seatType {
		return []grn.GRN{address}
	}
	return []grn.GRN{address, grn.New(address.Organization, botType, registration.IdentifierPrefix+address.Identifier)}
}

// SendDirectMessage sends one message to one person or bot of the
// organization (garam ADR-0498).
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
	u, err := s.actor(r)
	if err != nil {
		return none, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, message.ActionSend)
	if err != nil {
		return none, err
	}
	if err := s.directConfigured(); err != nil {
		return none, err
	}
	// A bot is no member and is suspended by its own switch.
	if c.user.GRN.ServiceType == user.ServiceType {
		if err := s.notSuspended(r.Context(), c); err != nil {
			return none, err
		}
	}
	var req apigen.DirectMessageDraft
	if err := decodeJSON(r, &req); err != nil {
		return none, err
	}
	to, err := recipientAt(c.org, req.To)
	if err != nil {
		return none, err
	}
	d := directmessage.Draft{RequestID: req.RequestId, From: c.user.GRN, To: to, Body: req.Body}
	ctx := audit.OnBehalfOf(r.Context(), c.user.OnBehalfOf)
	if to.ServiceType != user.ServiceType {
		return s.sendToBot(ctx, r, c, d)
	}
	if c.user.GRN.ServiceType != user.ServiceType {
		if d, err = s.fromBot(r.Context(), c, d); err != nil {
			return none, err
		}
	}
	if err := s.authorize(r, c.org, c.user, message.ActionSend); err != nil {
		return none, err
	}
	if err := d.Validate(); err != nil {
		return none, err
	}
	return s.directMessages.Send(ctx, c.org, d)
}

// fromBot is d as a bot sends it to a person: from its address, and
// counted in what reaches someone an hour, which is counted with the
// people it brings into tasks.
func (s *Server) fromBot(ctx context.Context, c *caller, d directmessage.Draft) (directmessage.Draft, error) {
	at, found, err := s.contacts.At(ctx, c.org, c.user.GRN.String())
	if err != nil {
		return d, err
	}
	if !found {
		return d, directmessage.ErrNotFound
	}
	if d.From, err = grn.Parse(at.ID); err != nil {
		return d, errorx.Wrap(err, "stored address", errorx.KindInternal)
	}
	key := c.org.String() + " " + c.user.GRN.String()
	// A store may run its transaction again, which is still one send.
	counted := false
	d.Admit = func() error {
		if counted {
			return nil
		}
		if err := s.taskBrings.Check(key); err != nil {
			return directmessage.ErrLimit
		}
		counted = true
		return nil
	}
	return d, nil
}

// sendToBot keeps d as the mail of the bot it names, with the rights of
// any mail to that bot.
func (s *Server) sendToBot(ctx context.Context, r *http.Request, c *caller, d directmessage.Draft) (directmessage.Message, error) {
	var none directmessage.Message
	to, found, err := s.contacts.At(ctx, c.org, d.To.String())
	if err != nil {
		return none, err
	}
	found = found && to.ID == d.To.String() && to.Kind == contact.Bot
	// bot stays none where nothing takes mail there now.
	var bot grn.GRN
	switch {
	case found && !to.Vacant():
		if bot, err = grn.Parse(to.GRN); err != nil {
			return none, errorx.Wrap(err, "stored bot", errorx.KindInternal)
		}
		if err := s.mayMail(r.Context(), c, bot); err != nil {
			if errorx.IsKind(err, errorx.KindNotFound) {
				err = directmessage.ErrNotFound
			}
			return none, err
		}
		if to.Stopped {
			bot = grn.GRN{}
		}
	default:
		// An empty seat is told of to whoever may list the seats, and a
		// bot that is gone to whoever wrote with it.
		known := false
		if found {
			if known, err = s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionBotRead); err != nil {
				return none, err
			}
		}
		if !known && c.user.GRN.ServiceType == user.ServiceType {
			latest, err := s.conversation(ctx, c, d.To, listfilter.Filter{Limit: 1})
			if err != nil {
				return none, err
			}
			known = len(latest) > 0
		}
		if !known {
			return none, directmessage.ErrNotFound
		}
	}
	if err := d.Validate(); err != nil {
		return none, err
	}
	if err := registration.ValidateBody(d.Body); err != nil {
		return none, err
	}
	return s.directMessages.SendToBot(ctx, c.org, d, bot)
}

// ListDirectMessages answers the caller's messages with one person or
// bot. No parameter names two others, so nobody is answered a
// conversation that is not theirs.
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
	who, err := recipientAt(c.org, params.With)
	if err != nil || who == c.user.GRN {
		return none, directmessage.ErrNotFound
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, directmessage.MaxPage)
	if err != nil {
		return none, err
	}
	var with apigen.DirectMessageCounterpart
	var canSend bool
	if who.ServiceType == user.ServiceType {
		with, canSend, err = s.personWith(r, c, who)
	} else {
		with, canSend, err = s.botWith(r, c, who)
	}
	if err != nil {
		return none, err
	}
	if !canSend {
		latest, err := s.conversation(r.Context(), c, who, listfilter.Filter{Limit: 1})
		if err != nil {
			return none, err
		}
		if len(latest) == 0 {
			return none, directmessage.ErrNotFound
		}
	}
	found, err := s.conversation(r.Context(), c, who, page.Filter())
	if err != nil {
		return none, err
	}
	found, next := listfilter.Cut(found, page, func(m directmessage.Message) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	out := apigen.DirectMessageList{
		Messages: make([]apigen.DirectMessage, len(found)),
		With:     with, CanSend: canSend, NextPageToken: next,
	}
	// A page is read oldest first.
	for i, m := range found {
		out.Messages[len(found)-1-i] = directToAPI(m)
	}
	return out, nil
}

// personWith is the person of a conversation and whether a send to them
// is accepted now.
func (s *Server) personWith(r *http.Request, c *caller, who grn.GRN) (apigen.DirectMessageCounterpart, bool, error) {
	out := apigen.DirectMessageCounterpart{Id: who.String(), Kind: apigen.DirectMessageWithPerson}
	other, err := s.directMessages.Other(r.Context(), c.org, c.user.GRN, who)
	if err != nil {
		return out, false, err
	}
	out.Deleted = other.Deleted
	// The name of one the caller has nothing to do with is not answered:
	// the conversation itself is not, below.
	if !other.Deleted {
		out.Name = given(other.Name)
	}
	if !other.Reachable() {
		return out, false, nil
	}
	// A question nobody acts on, so a refusal is no attempt.
	canSend, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, message.ActionSend)
	return out, canSend, err
}

// botWith is the bot of a conversation and whether a send to it is
// accepted now.
func (s *Server) botWith(r *http.Request, c *caller, who grn.GRN) (apigen.DirectMessageCounterpart, bool, error) {
	out := apigen.DirectMessageCounterpart{Id: who.String(), Kind: apigen.DirectMessageWithBot}
	at, found, err := s.contacts.At(r.Context(), c.org, who.String())
	if err != nil || !found || at.ID != who.String() || at.Kind != contact.Bot {
		return out, false, err
	}
	named := out
	named.Name, named.Look = given(at.Name), lookToAPI(at.Look)
	if at.Vacant() || at.Stopped {
		return named, false, nil
	}
	bot, err := grn.Parse(at.GRN)
	if err != nil {
		return out, false, errorx.Wrap(err, "stored bot", errorx.KindInternal)
	}
	err = s.mayMail(policydecision.AsProbe(r.Context()), c, bot)
	if errorx.IsKind(err, errorx.KindNotFound) {
		// A bot the caller may read no more is not told of again.
		return out, false, nil
	}
	return named, err == nil, err
}

// conversation answers what the caller and who wrote each other, the
// latest first: what is kept as a message and, of a bot, its mail and
// what waits at its empty seat.
func (s *Server) conversation(ctx context.Context, c *caller, who grn.GRN, f listfilter.Filter) ([]directmessage.Message, error) {
	me := c.user.GRN
	out, err := s.directMessages.Conversation(ctx, c.org, me, who, f)
	if err != nil || who.ServiceType == user.ServiceType {
		return out, err
	}
	mail, err := s.registrations.Between(ctx, mailNames(who), me, f)
	if err != nil {
		return nil, err
	}
	for _, m := range mail {
		said := directmessage.Message{ID: m.ID, From: me.String(), To: who.String(), Body: m.Body, Outside: m.Outside, CreatedAt: m.CreatedAt}
		if m.Direction == registration.DirectionOut {
			said.From, said.To = said.To, said.From
		}
		out = append(out, said)
	}
	if who.ServiceType == seatType {
		left, err := s.seats.LeftAt(ctx, who, me, f)
		if err != nil {
			return nil, err
		}
		for _, m := range left {
			out = append(out, directmessage.Message{ID: m.ID, From: me.String(), To: who.String(), Body: m.Body, CreatedAt: m.CreatedAt})
		}
	}
	slices.SortFunc(out, func(a, b directmessage.Message) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	return out[:min(len(out), f.Limit)], nil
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
	if err := s.directConfigured(); err != nil {
		return out, err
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
	mailed, err := s.registrations.LatestMail(ctx, c.org, c.user.GRN)
	if err != nil {
		return nil, err
	}
	// What waits at an empty seat dates nobody: such a seat is not
	// listed, and the mail goes to the bot that takes it.
	for address, at := range mailed {
		if at.After(latest[address]) {
			latest[address] = at
		}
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
