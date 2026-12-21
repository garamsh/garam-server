package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// botCall is what a route a registered bot calls reads before it acts:
// the bot's delegated token in the Authorization header, and that it
// stands for the bot the path names (ADR-0374 decision 1). A session
// never opens the bot's mail or its access record, so a request
// presenting anything else is refused as unauthenticated. A token of
// another bot is not found here, so it cannot tell which bots exist.
func (s *Server) botCall(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (grn.GRN, error) {
	who, err := s.botActor(r, orgSlug, slug, action)
	if err != nil {
		return grn.GRN{}, err
	}
	return who.GRN, nil
}

// botActor is botCall that answers the party the policy service is
// asked about: the bot and the owner its token speaks for, so a
// question about a page is never put about the bot alone.
func (s *Server) botActor(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (*user.User, error) {
	if !delegatedPresented(r) {
		return nil, identity.ErrDelegationRefused
	}
	u, err := s.delegated(r)
	if err != nil {
		return nil, err
	}
	if u.GRN != registration.NewBotGRN(orgGRN(orgSlug), slug) {
		return nil, registration.ErrBotNotFound
	}
	if err := identity.RequireScope(u.Scope, action); err != nil {
		return nil, err
	}
	return u, nil
}

// ListRegisteredBotMail answers the mail waiting for the bot that
// presents its token.
func (s *Server) ListRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	mail, err := s.registrations.Waiting(r.Context(), held, registration.MaxMail)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mailListToAPI(mail))
}

// TakeRegisteredBotMail marks mail the bot read as taken.
func (s *Server) TakeRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, mail apigen.RegisteredBotMailId) {
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.registrations.Take(r.Context(), held, mail); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// ReplyRegisteredBotMail stores the bot's answer to mail it holds.
func (s *Server) ReplyRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, mail apigen.RegisteredBotMailId) {
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotMailBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := registration.ValidateBody(req.Body); err != nil {
		writeError(w, err)
		return
	}
	m, err := s.registrations.Reply(r.Context(), held, mail, req.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, mailToAPI(m))
}

// RecordRegisteredBotAccess stores that the PC's owner or a personal
// bot opened the bot's mailbox or chat, as the desktop reports it with
// the bot's token.
func (s *Server) RecordRegisteredBotAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotAccessBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	actor, target := registration.Actor(req.Actor), registration.Target(req.Target)
	if err := registration.ValidateAccess(actor, target, req.OpenedAt, time.Now()); err != nil {
		writeError(w, err)
		return
	}
	a, err := s.registrations.RecordAccess(r.Context(), held, actor, target, req.OpenedAt)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, accessToAPI(a))
}

// ListRegisteredBotAccess answers who opened the bot's mailbox or chat
// to a holder of iam:bot.register. Anyone else, the bot's owner
// included unless they hold it, finds the registration not found.
func (s *Server) ListRegisteredBotAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, params apigen.ListRegisteredBotAccessParams) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOf(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	held, err := s.registrar(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	if !held {
		writeError(w, registration.ErrBotNotFound)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, registration.MaxTraceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := s.registrations.Accesses(r.Context(), b.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	entries, next := listfilter.Cut(entries, p, func(a registration.Access) listfilter.Cursor { return listfilter.At(a.OpenedAt, a.ID) })
	out := apigen.BotAccessList{Entries: make([]apigen.BotAccess, 0, len(entries)), NextPageToken: next}
	for _, a := range entries {
		out.Entries = append(out.Entries, accessToAPI(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func accessToAPI(a registration.Access) apigen.BotAccess {
	return apigen.BotAccess{
		Id: a.ID, Bot: a.Bot.String(), Actor: apigen.BotAccessActor(a.Actor), Target: apigen.BotAccessTarget(a.Target),
		OpenedAt: a.OpenedAt, RecordedAt: a.RecordedAt,
	}
}

// actor is who a route the board and Cowork share with bots acts
// for: the signed-in person, or, where the request carries a
// delegated token, that bot on its owner's behalf. The bot stands in
// the person's place with its own GRN, so every check and every record
// the route makes is the bot's, and the policy service decides it as
// the principal (ADR-0275).
func (s *Server) actor(r *http.Request) (*user.User, error) {
	if delegatedPresented(r) {
		return s.delegated(r)
	}
	return s.currentUser(r)
}

// isRegisteredBot says whether u is a registered bot standing in a
// person's place, which only actor builds.
func isRegisteredBot(u *user.User) bool {
	return u.GRN.ServiceType == registration.ServiceType
}

// ListOrgRegisteredBotAccess answers who opened any of the
// organization's registered bots' mailboxes or chats, to a holder of
// iam:bot.register: what ListRegisteredBotAccess answers for one bot,
// for all of them in one read (ADR-0282).
func (s *Server) ListOrgRegisteredBotAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgRegisteredBotAccessParams) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, c.org, c.user, org.ActionBotRegister); err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, registration.MaxTraceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := s.registrations.OrgAccesses(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	entries, next := listfilter.Cut(entries, p, func(a registration.OrgAccess) listfilter.Cursor { return listfilter.At(a.OpenedAt, a.ID) })
	out := apigen.OrgBotAccessList{Entries: make([]apigen.OrgBotAccess, 0, len(entries)), NextPageToken: next}
	for _, a := range entries {
		out.Entries = append(out.Entries, apigen.OrgBotAccess{
			Id: a.ID, Bot: a.Bot.String(), BotName: a.BotName, Actor: apigen.OrgBotAccessActor(a.Actor),
			Target: apigen.OrgBotAccessTarget(a.Target), OpenedAt: a.OpenedAt, RecordedAt: a.RecordedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
