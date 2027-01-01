package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// EmailSendBody bounds the body of a send: its 1 MiB of text, as JSON
// writes it at the longest, and the rest. The composition root holds a
// request to it.
const EmailSendBody = 7 << 20

// WithEmailSends gives the server what takes bots' sends (ADR-0476
// decisions 14 to 18). A server without it answers them unavailable.
func (s *Server) WithEmailSends(out *agentemail.Outbound) *Server {
	s.emailOutbound = out
	return s
}

// SendBotEmail takes what a bot asks to send, with the bot's credential
// and no person's session. How the run it is asked in began, and what is
// in it, are read from garam's own rows and never from the request.
func (s *Server) SendBotEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	asking, err := s.emailSender(r, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.emailOutbound == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "email is not sent here"))
		return
	}
	var body apigen.EmailSendRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	asked, err := askedSend(body)
	if err != nil {
		writeError(w, err)
		return
	}
	send, err := s.emailOutbound.Ask(r.Context(), o, bot, agentemail.Making{Asked: asked, Asking: asking})
	if err != nil {
		writeEmailSendError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, emailSend(send))
}

// emailSender holds a request to the bot's own credential or token, and
// answers what is known of the run it was made in. A credential names no
// run.
func (s *Server) emailSender(r *http.Request, bot grn.GRN) (agentemail.Asking, error) {
	var u *user.User
	if delegatedPresented(r) {
		var err error
		if u, err = s.delegated(r); err != nil {
			return agentemail.Asking{}, err
		}
		if u.GRN != bot {
			return agentemail.Asking{}, registration.ErrBotNotFound
		}
		if err := identity.RequireScope(u.Scope, org.ActionEmailSend); err != nil {
			return agentemail.Asking{}, err
		}
		return agentemail.Asking{PersonBegan: u.BotRunByPerson, Outside: u.BotRunOutside}, nil
	}
	_, err := s.botWithCredential(r, apigen.Org(bot.Organization), apigen.RegisteredBotSlug(bot.Identifier))
	return agentemail.Asking{}, err
}

// askedSend reads a request. No run is yet given an email by garam, so
// none may be answered.
func askedSend(body apigen.EmailSendRequest) (agentemail.Asked, error) {
	out := agentemail.Asked{ID: body.Id, To: body.To, Subject: body.Subject, Text: body.Text}
	var err error
	if out.From, err = uuid.Parse(body.From); err != nil {
		return agentemail.Asked{}, agentemail.ErrNoFrom
	}
	if body.Answers != nil {
		return agentemail.Asked{}, agentemail.ErrNotFound
	}
	return out, nil
}

// writeEmailSendError answers a refused send, with when one past a limit
// may be asked again.
func writeEmailSendError(w http.ResponseWriter, err error) {
	var limited *agentemail.SendLimited
	if errors.As(err, &limited) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(limited.RetryAfter.Seconds())))))
	}
	writeError(w, err)
}

func emailSend(s agentemail.Send) apigen.EmailSend {
	thread, revision, kind := s.Thread.String(), s.Revision, apigen.EmailAddressKind(agentemail.KindOwn)
	out := apigen.EmailSend{
		Id: s.ID.String(), State: apigen.EmailSendState(s.State), Revision: &revision, Thread: &thread,
		FromName: &s.Content.FromName, Subject: &s.Content.Subject, Text: &s.Content.Text, CreatedAt: &s.CreatedAt,
	}
	if s.From != "" {
		out.From = &apigen.EmailAddress{Id: s.AddressID.String(), Address: s.From, Kind: &kind}
	}
	to := make([]apigen.EmailRecipient, 0, len(s.Content.To))
	for _, address := range s.Content.To {
		to = append(to, apigen.EmailRecipient{Address: address})
	}
	out.To = &to
	if s.Content.ReplyTo != "" {
		out.ReplyTo = &s.Content.ReplyTo
	}
	if len(s.Why) > 0 {
		why := make([]apigen.EmailWaitReason, 0, len(s.Why))
		for _, reason := range s.Why {
			why = append(why, apigen.EmailWaitReason(reason))
		}
		out.Why = &why
	}
	if s.State == agentemail.SendWaiting {
		lapses := s.CreatedAt.Add(agentemail.LapsesAfter)
		out.LapsesAt = &lapses
	}
	if s.Again != uuid.Nil {
		again := s.Again.String()
		out.Again = &again
	}
	return out
}
