package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errNoAnswer refuses an answer to a message whose writer has no mail
// of this organization's.
var errNoAnswer = errorx.New(errorx.KindFailedPrecondition, "who wrote this message takes no answer here")

// WithMailbox gives the server the queue of the messages addressed to
// bots, which a cluster's bot reads and takes beside its mail.
func (s *Server) WithMailbox(mailbox message.Mailbox) *Server {
	s.mailbox = mailbox
	return s
}

// botCall is what a route a registered bot calls reads before it acts:
// the credential in the Authorization header, and that it stands for the
// bot the path names. Only that credential opens the bot's mail and its
// access record; a session never does (ADR-0255 decision 2), so a
// request presenting one is refused as unauthenticated. A credential of
// another bot is not found here, so it cannot tell which bots exist.
func (s *Server) botCall(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (grn.GRN, error) {
	who, err := s.botActor(r, orgSlug, slug, action)
	if err != nil {
		return grn.GRN{}, err
	}
	return who.GRN, nil
}

// botActor is botCall that answers the party the policy service is
// asked about: the bot, and the owner a delegated token speaks for, so
// a question about a page is never put about the bot alone.
func (s *Server) botActor(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (*user.User, error) {
	held, owner, scope, err := s.botParty(r, orgSlug, slug, action)
	if err != nil {
		return nil, err
	}
	return &user.User{GRN: held, OnBehalfOf: owner, Scope: scope}, nil
}

// botOrDelegated is botCall that also takes the bot's delegated token,
// and answers the owner that token speaks for, zero for the bot's own
// credential (ADR-0374 decision 1).
func (s *Server) botOrDelegated(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (grn.GRN, grn.GRN, error) {
	held, owner, _, err := s.botParty(r, orgSlug, slug, action)
	return held, owner, err
}

// botParty is botOrDelegated that also answers the scope of a
// delegated token. A route of Cowork is refused here while the
// organization has it off, after the bot is known to be its own.
func (s *Server) botParty(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (grn.GRN, grn.GRN, []string, error) {
	held, owner, scope, err := s.botAsking(r, orgSlug, slug, action)
	if err == nil && ofCowork(r.Pattern) {
		err = s.requireCowork(r.Context(), orgGRN(orgSlug))
	}
	if err != nil {
		return grn.GRN{}, grn.GRN{}, nil, err
	}
	return held, owner, scope, nil
}

// botAsking is which bot presents its credential or its delegated
// token.
func (s *Server) botAsking(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (grn.GRN, grn.GRN, []string, error) {
	if delegatedPresented(r) {
		u, err := s.delegated(r)
		if err != nil {
			return grn.GRN{}, grn.GRN{}, nil, err
		}
		if u.GRN != registration.NewBotGRN(orgGRN(orgSlug), slug) {
			return grn.GRN{}, grn.GRN{}, nil, registration.ErrBotNotFound
		}
		if err := identity.RequireScope(u.Scope, action); err != nil {
			return grn.GRN{}, grn.GRN{}, nil, err
		}
		return u.GRN, u.OnBehalfOf, u.Scope, nil
	}
	held, err := s.botWithCredential(r, orgSlug, slug)
	return held, grn.GRN{}, nil, err
}

func (s *Server) botWithCredential(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) (grn.GRN, error) {
	if s.registrations == nil {
		return grn.GRN{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, registration.CredentialPrefix) {
		return grn.GRN{}, registration.ErrCredentialInvalid
	}
	held, err := s.credentialBot(r, token)
	if err != nil {
		return grn.GRN{}, err
	}
	if held != registration.NewBotGRN(orgGRN(orgSlug), slug) {
		return grn.GRN{}, registration.ErrBotNotFound
	}
	return held, nil
}

// IssueRegisteredBotCredential gives a holder of iam:bot.pc-host on an
// active registration's bot, which its owner is, the credential the bot
// acts with. It is the one answer that carries the secret; garam keeps
// its hash.
func (s *Server) IssueRegisteredBotCredential(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOn(r, c, bot, org.ActionBotPcHost)
	if err != nil {
		writeError(w, err)
		return
	}
	cred, err := registration.NewCredential()
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.registrations.IssueCredential(r.Context(), b.GRN, cred.Hash); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.RegisteredBotCredential{Bot: b.GRN.String(), Token: cred.Token})
}

// ListRegisteredBotMail answers a page of the mail waiting for the bot
// that presents its credential, the oldest first: its own, the messages
// of its mailbox, what teams answered it, and with teamMail what it
// receives for a team.
func (s *Server) ListRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, params apigen.ListRegisteredBotMailParams) {
	who, err := s.botActor(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, registration.MaxMail)
	if err != nil {
		writeError(w, err)
		return
	}
	mail, err := s.registrations.Waiting(r.Context(), who.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	out := mailListToAPI(mail)
	if s.mailbox != nil {
		messages, err := s.mailbox.Waiting(r.Context(), who.GRN, p.Filter())
		if err != nil {
			writeError(w, err)
			return
		}
		for _, m := range messages {
			out.Mail = append(out.Mail, mailboxToAPI(m))
		}
	}
	var stopped *listfilter.Cursor
	if s.teamMail != nil {
		c := &caller{org: orgGRN(orgSlug), user: who}
		teams, at, err := s.teamMailOfBot(r.Context(), c, p, params.TeamMail != nil && *params.TeamMail)
		if err != nil {
			writeError(w, err)
			return
		}
		out.Mail, stopped = append(out.Mail, teams...), at
	}
	out.Mail, out.NextPageToken = pageOfBotMail(out.Mail, p.Size, stopped)
	if out.Mail, err = asGiven(s, r, out.Mail, markedMail); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// markedMail reads the mark of mail as it is answered, and none as not
// known.
func markedMail(m apigen.BotMail) bool { return m.Outside == nil || *m.Outside }

// TakeRegisteredBotMail marks mail the bot read as taken, completes a
// message of its mailbox, and has it hold a piece it receives for a
// team.
func (s *Server) TakeRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, mail apigen.RegisteredBotMailId) {
	who, err := s.botActor(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	err = s.registrations.Take(r.Context(), who.GRN, mail)
	if errorx.IsKind(err, errorx.KindNotFound) && s.mailbox != nil {
		err = s.mailbox.Take(r.Context(), who.GRN, message.ID(mail))
	}
	if errorx.IsKind(err, errorx.KindNotFound) && s.teamMail != nil {
		if err = s.teamMail.TakeAnswer(r.Context(), orgGRN(orgSlug), who.GRN, mail); errorx.IsKind(err, errorx.KindNotFound) {
			_, err = s.teamMail.Hold(r.Context(), orgGRN(orgSlug), mail, partyIn(who), s.maySend)
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// ReplyRegisteredBotMail stores the bot's answer to mail it holds. An
// answer to another bot reaches it as mail does, so it asks what mail to
// that bot asks (ADR-0388). So does an answer to a message of its
// mailbox.
func (s *Server) ReplyRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, mail apigen.RegisteredBotMailId) {
	who, err := s.botActor(r, orgSlug, bot, message.ActionSend)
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
	held, err := s.registrations.Held(r.Context(), who.GRN, mail)
	if errorx.IsKind(err, errorx.KindNotFound) && s.mailbox != nil {
		received, err := s.mailbox.Received(r.Context(), who.GRN, message.ID(mail))
		if err == nil {
			m, err := s.answerMessage(r, orgGRN(orgSlug), who, received, req.Body)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, mailToAPI(m))
			return
		}
		if !errorx.IsKind(err, errorx.KindNotFound) {
			writeError(w, err)
			return
		}
	}
	if errorx.IsKind(err, errorx.KindNotFound) && s.teamMail != nil {
		out, err := s.answerAsTeam(r, &caller{org: orgGRN(orgSlug), user: who}, mail, req.Body)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, out)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if held.Person.ServiceType == registration.ServiceType {
		if err := s.authorizeOn(r, orgGRN(orgSlug), held.Person, who, message.ActionSend); err != nil {
			writeError(w, err)
			return
		}
	}
	m, err := s.registrations.Reply(audit.OnBehalfOf(r.Context(), who.OnBehalfOf), who.GRN, mail, req.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, mailToAPI(m))
}

// answerMessage stores the bot's answer to a message of its mailbox as
// mail to the bot that wrote it. A writer of another organization, one
// garam cannot vouch for and one that is no bot hold no mail here.
func (s *Server) answerMessage(r *http.Request, orgOf grn.GRN, who *user.User, m *message.Message, body string) (registration.Mail, error) {
	if m.Standing() != message.StandingInOrg || m.Sender.ServiceType != registration.ServiceType {
		return registration.Mail{}, errNoAnswer
	}
	if err := s.authorizeOn(r, orgOf, m.Sender, who, message.ActionSend); err != nil {
		return registration.Mail{}, err
	}
	return s.registrations.Send(audit.OnBehalfOf(r.Context(), who.OnBehalfOf), m.Sender, who.GRN, body)
}

// RecordRegisteredBotAccess stores that the PC's owner or a personal bot
// opened the bot's mailbox or chat, as the desktop reports it with the
// bot's credential.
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
	c, err := s.registrationCall(r, s.reader, orgSlug)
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

// botCredentialPresented says whether a request carries a registered
// bot's credential, which is read by it alone: a request that presents
// one is never read as a session (ADR-0255, ADR-0275).
func botCredentialPresented(r *http.Request) bool {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	return found && strings.EqualFold(scheme, "Bearer") && strings.HasPrefix(token, registration.CredentialPrefix)
}

// actingBot answers the active bot a request's credential stands for.
func (s *Server) actingBot(r *http.Request) (grn.GRN, error) {
	if s.registrations == nil {
		return grn.GRN{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	_, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return s.credentialBot(r, token)
}

// betweenRuns are the routes that a registered bot's own credential opens
// whether or not its owner began a run of it: those its hub asks while the
// bot is at no work, and an app connection's token for its gateway, which
// knows no run (garam ADR-0481 decision 17). What is read there says
// its mark, which the hub says of the run it puts it into.
var betweenRuns = map[string]bool{
	"PUT /v1/orgs/{org}/registered-bots/{bot}/presence":            true,
	"GET /v1/orgs/{org}/registered-bots/{bot}/mail":                true,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/taking": true,
	"POST /v1/orgs/{org}/registered-bots/{bot}/access":             true,
	connectionTokenRoute: true,
}

// connectionTokenRoute answers an app connection's token.
const connectionTokenRoute = "POST /v1/orgs/{org}/registered-bots/{bot}/connections/token"

// mailReplyRoute stores a bot's answer to mail it holds.
const mailReplyRoute = "POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/reply"

// askedByHub reports whether r is at a route a bot's hub asks with no run
// of the bot in hand, where a delegated token that names none is taken:
// those of [betweenRuns] and an answer to mail that the hub carries once
// the run that wrote it is over, which bears the mark as what any run
// garam does not know writes. An app connection's token is not among
// them: a connection is used by a bot at work, so what asks for it by
// delegation names the run.
func askedByHub(r *http.Request) bool {
	return r.Pattern == mailReplyRoute || betweenRuns[r.Pattern] && r.Pattern != connectionTokenRoute
}

// credentialBot is the bot whose credential token is, held to what a
// bot's token is (ADR-0362 decision 9): a bot whose owner may not act,
// or that is switched off, is refused as a credential that is not
// valid, and one whose owner began a run of it with [botrun.ErrNone] but
// at the routes of [betweenRuns].
func (s *Server) credentialBot(r *http.Request, token string) (grn.GRN, error) {
	ctx := r.Context()
	bot, err := s.registrations.Authenticate(ctx, registration.HashCredential(token))
	if err != nil {
		return grn.GRN{}, err
	}
	if err := s.refuseErased(ctx, orgGRN(bot.Organization)); err != nil {
		return grn.GRN{}, err
	}
	if s.orgs == nil || s.botRecords == nil {
		return grn.GRN{}, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	owner, err := identity.NewStanding(s.registrations, s.orgs, s.botRecords).RegisteredOwner(ctx, bot)
	switch {
	case errors.Is(err, identity.ErrNotDelegable), errors.Is(err, identity.ErrBotSwitchedOff):
		return grn.GRN{}, registration.ErrCredentialInvalid
	case err != nil:
		return grn.GRN{}, err
	}
	if s.runs == nil {
		return grn.GRN{}, errNoBotRuns
	}
	if !betweenRuns[r.Pattern] {
		begun, err := s.runs.Begun(ctx, bot)
		if err == nil && begun {
			err = botrun.ErrNone
		}
		if err != nil {
			return grn.GRN{}, err
		}
	}
	orgchange.ByBot(ctx, bot.String(), owner.String())
	return bot, nil
}

// actor is who a route the board and the Store share acts for: the
// signed-in person, or, where the request carries a registered bot's
// credential, that bot acting as itself. The bot stands in the person's
// place with its own GRN alone, so every check and every record the
// route makes is the bot's, and the policy service decides it as the
// principal (ADR-0275). A route lists the credential among its
// securitySchemes to be one a bot calls.
func (s *Server) actor(r *http.Request) (*user.User, error) {
	if delegatedPresented(r) {
		return s.delegated(r)
	}
	if !botCredentialPresented(r) {
		return s.currentUser(r)
	}
	b, err := s.actingBot(r)
	if err != nil {
		return nil, err
	}
	return &user.User{GRN: b}, nil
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
	c, err := s.registrationCall(r, s.reader, orgSlug)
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
