package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/registration"
)

// botCall is what a route a registered bot calls reads before it acts:
// the credential in the Authorization header, and that it stands for the
// bot the path names. Only that credential opens the bot's mail and its
// access record; a session never does (ADR-0255 decision 2), so a
// request presenting one is refused as unauthenticated. A credential of
// another bot is not found here, so it cannot tell which bots exist.
func (s *Server) botCall(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) (grn.GRN, error) {
	if s.registrations == nil {
		return grn.GRN{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, registration.CredentialPrefix) {
		return grn.GRN{}, registration.ErrCredentialInvalid
	}
	held, err := s.registrations.Authenticate(r.Context(), registration.HashCredential(token))
	if err != nil {
		return grn.GRN{}, err
	}
	if held != registration.NewBotGRN(orgGRN(orgSlug), slug) {
		return grn.GRN{}, registration.ErrBotNotFound
	}
	return held, nil
}

// IssueRegisteredBotCredential gives the owner of an active registration
// the credential the bot acts with. It is the one answer that carries
// the secret; garam keeps its hash.
func (s *Server) IssueRegisteredBotCredential(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.ownedRegistration(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	cred, err := registration.NewCredential()
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.registrations.IssueCredential(r.Context(), b.GRN, c.user.GRN, cred.Hash); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.RegisteredBotCredential{Bot: b.GRN.String(), Token: cred.Token})
}

// ListRegisteredBotMail answers the mail waiting for the bot that
// presents its credential.
func (s *Server) ListRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, err := s.botCall(r, orgSlug, bot)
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
	held, err := s.botCall(r, orgSlug, bot)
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
	held, err := s.botCall(r, orgSlug, bot)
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

// RecordRegisteredBotAccess stores that the PC's owner or a personal bot
// opened the bot's mailbox or chat, as the desktop reports it with the
// bot's credential.
func (s *Server) RecordRegisteredBotAccess(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, err := s.botCall(r, orgSlug, bot)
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
	before := time.Now().UTC().Add(time.Minute)
	if params.Before != nil {
		before = *params.Before
	}
	entries, err := s.registrations.Accesses(r.Context(), b.GRN, before, registration.MaxTraceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotAccessList{Entries: make([]apigen.BotAccess, 0, len(entries))}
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
