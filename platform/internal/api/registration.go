package api

import (
	"context"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// memberPCNotice is what the organization reads beside a registered
// bot that runs on a member's PC (ADR-0251): the PC's owner and their
// personal bot can open it, which the organization is told before it
// accepts and not afterwards.
const memberPCNotice = "runs on a member PC; the PC owner and their personal bot can open it"

// WithRegistrations gives the server the store of the personal bots
// members register with organizations, and their mail (ADR-0251). A
// server without it answers those routes unavailable.
func (s *Server) WithRegistrations(store registration.Store) *Server {
	s.registrations = store
	return s
}

// registrationCall is what a registration route reads before it acts:
// the signed-in person, who must be a member of the organization. What
// else the route needs is its own check.
func (s *Server) registrationCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.registrations == nil {
		return nil, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	return s.callerIn(r, orgGRN(orgSlug), u)
}

// registrationOf reads the registration the path names. A registration
// of another organization is not found here, though the GRN names this
// one: the store reads the row, not the name.
func (s *Server) registrationOf(ctx context.Context, c *caller, slug apigen.RegisteredBotSlug) (*registration.Bot, error) {
	b, err := s.registrations.Get(ctx, registration.NewBotGRN(c.org, slug))
	if err != nil {
		return nil, err
	}
	if b.Organization != c.org {
		return nil, registration.ErrBotNotFound
	}
	return b, nil
}

// ownedRegistration reads a registration only its owner may act on. To
// anyone else it is not found.
func (s *Server) ownedRegistration(ctx context.Context, c *caller, slug apigen.RegisteredBotSlug) (*registration.Bot, error) {
	b, err := s.registrationOf(ctx, c, slug)
	if err != nil {
		return nil, err
	}
	if b.Owner != c.user.GRN {
		return nil, registration.ErrBotNotFound
	}
	return b, nil
}

// registrar reports whether the caller holds iam:bot.register in the
// organization, which a denial is not recorded for.
func (s *Server) registrar(r *http.Request, c *caller) (bool, error) {
	return s.allows(r, c, c.org, org.ActionBotRegister)
}

func offerOf(o apigen.BotOffer) registration.Offer {
	return registration.Offer{
		Name: o.Name, Soul: o.Soul,
		RunsOn: registration.RunsOn(o.RunsOn), Isolation: registration.Isolation(o.Isolation),
	}
}

// RequestBotRegistration records a member's offer of a personal bot,
// by its SOUL alone.
func (s *Server) RequestBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotOffer
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	offer := offerOf(req)
	if err := registration.ValidateOffer(offer); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrations.Request(r.Context(), c.org, c.user.GRN, offer)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, registeredBotToAPI(b, true))
}

// InviteBotRegistration asks a member to register a bot.
func (s *Server) InviteBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, c.org, c.user, org.ActionBotRegister); err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotInvitation
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	member, err := grn.Parse(req.User)
	if err != nil {
		writeError(w, errorx.Wrap(err, "user is not a GRN", errorx.KindInvalidArgument))
		return
	}
	if err := registration.ValidateName(req.Name); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrations.Invite(r.Context(), c.org, member, req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, registeredBotToAPI(b, true))
}

// ListRegisteredBots answers the organization's active registered bots
// with their owners, where each runs and its isolation.
func (s *Server) ListRegisteredBots(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if s.registrations == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "registered bots are not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, orgGRN(orgSlug), u, org.ActionBotRead); err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.registrations.ListActive(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotsToAPI(bots))
}

// ListBotRegistrations answers every registration to a holder of
// iam:bot.register, and the caller's own to any other member.
func (s *Server) ListBotRegistrations(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	all, err := s.registrar(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	var only *grn.GRN
	if !all {
		only = &c.user.GRN
	}
	bots, err := s.registrations.ListAll(r.Context(), c.org, only)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotsToAPI(bots))
}

// GetBotRegistration answers one registration with its SOUL to its
// owner and to a holder of iam:bot.register. To anyone else it is not
// found.
func (s *Server) GetBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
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
	if err := s.ownerOrRegistrar(r, c, b); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(*b, true))
}

// ownerOrRegistrar passes the registration's owner and a holder of
// iam:bot.register, and answers anyone else that it is not found.
func (s *Server) ownerOrRegistrar(r *http.Request, c *caller, b *registration.Bot) error {
	if b.Owner == c.user.GRN {
		return nil
	}
	held, err := s.registrar(r, c)
	if err != nil {
		return err
	}
	if !held {
		return registration.ErrBotNotFound
	}
	return nil
}

// ReviseBotSoul replaces the SOUL of the owner's requested registration.
func (s *Server) ReviseBotSoul(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotSoul
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := registration.ValidateSoul(req.Soul); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.ownedRegistration(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.ReviseSoul(r.Context(), b.GRN, c.user.GRN, req.Soul)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(updated, true))
}

// ApproveBotRegistration accepts a member's offer, as the SOUL
// version the administrator read.
func (s *Server) ApproveBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.authorize(r, c.org, c.user, org.ActionBotRegister); err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotApproval
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOf(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	approved, err := s.registrations.Approve(r.Context(), b.GRN, req.SoulVersion)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), c.org.String(), memberMark(b.GRN)...); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(approved, true))
}

// AnswerBotInvitation answers the organization's invitation by
// attaching the bot's SOUL. The registration is then requested, and an
// administrator accepts it with the SOUL in view.
func (s *Server) AnswerBotInvitation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotOffer
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	offer := offerOf(req)
	if err := registration.ValidateOffer(offer); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.ownedRegistration(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	answered, err := s.registrations.Answer(r.Context(), b.GRN, c.user.GRN, offer)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(answered, true))
}

// EndBotRegistration ends a registration, which the organization keeps
// with its mail.
func (s *Server) EndBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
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
	if err := s.ownerOrRegistrar(r, c, b); err != nil {
		writeError(w, err)
		return
	}
	if err := s.registrations.End(r.Context(), b.GRN); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), c.org.String(), memberMark(b.GRN)...); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// SetBotIsolation records the isolation the owner's desktop reports.
// It never refuses a bot.
func (s *Server) SetBotIsolation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotIsolationBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	isolation := registration.Isolation(req.Isolation)
	if err := registration.ValidateIsolation(isolation); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.ownedRegistration(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.SetIsolation(r.Context(), b.GRN, c.user.GRN, isolation)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(updated, true))
}

// SetBotRunsOn records where the owner runs the bot. A change after
// activation is shown to the organization and not asked again.
func (s *Server) SetBotRunsOn(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotRunsOnBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	runsOn := registration.RunsOn(req.RunsOn)
	if err := registration.ValidateRunsOn(runsOn); err != nil {
		writeError(w, err)
		return
	}
	b, err := s.ownedRegistration(r.Context(), c, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.SetRunsOn(r.Context(), b.GRN, c.user.GRN, runsOn)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotToAPI(updated, true))
}

// SendRegisteredBotMail stores mail from a member for an active
// registered bot of the organization. It wakes nothing, and only the
// bot reads it, with its own credential (ADR-0255).
func (s *Server) SendRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	if s.registrations == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "registered bots are not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	target := registration.NewBotGRN(orgGRN(orgSlug), bot)
	if err := s.authorizeOn(r, orgGRN(orgSlug), target, u, org.ActionBotRead); err != nil {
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
	held, err := s.registrations.Get(r.Context(), target)
	if err != nil {
		writeError(w, err)
		return
	}
	if held.Organization != orgGRN(orgSlug) {
		writeError(w, registration.ErrBotNotFound)
		return
	}
	m, err := s.registrations.Send(r.Context(), target, u.GRN, req.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, mailToAPI(m))
}

// ListMyBotReplies answers the replies registered bots sent the person.
func (s *Server) ListMyBotReplies(w http.ResponseWriter, r *http.Request, params apigen.ListMyBotRepliesParams) {
	if s.registrations == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "registered bots are not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, registration.MaxMail)
	if err != nil {
		writeError(w, err)
		return
	}
	mail, err := s.registrations.Replies(r.Context(), u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	mail, next := listfilter.Cut(mail, p, func(m registration.Mail) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	out := mailListToAPI(mail)
	out.NextPageToken = next
	writeJSON(w, http.StatusOK, out)
}

func registeredBotToAPI(b registration.Bot, withSoul bool) apigen.RegisteredBot {
	out := apigen.RegisteredBot{
		Grn: b.GRN.String(), Name: b.Name,
		State:     apigen.RegisteredBotState(b.State),
		StartedBy: apigen.RegisteredBotStartedBy(b.StartedBy),
		CreatedAt: b.CreatedAt,
	}
	out.Owner.Grn, out.Owner.Name = b.Owner.String(), b.OwnerName
	if b.RunsOn != "" {
		runsOn := apigen.BotRunsOn(b.RunsOn)
		out.RunsOn = &runsOn
	}
	if b.RunsOn == registration.RunsOnMemberPC {
		notice := memberPCNotice
		out.Notice = &notice
	}
	if b.Isolation != "" {
		isolation := apigen.BotIsolation(b.Isolation)
		out.Isolation = &isolation
	}
	if !b.DecidedAt.IsZero() {
		out.DecidedAt = &b.DecidedAt
	}
	if !b.TraceFullAt.IsZero() {
		out.TraceFullAt = &b.TraceFullAt
	}
	if !b.PlaceChangedAt.IsZero() {
		out.PlaceChangedAt = &b.PlaceChangedAt
	}
	if !b.EndedAt.IsZero() {
		out.EndedAt = &b.EndedAt
	}
	if withSoul && b.SoulVersion > 0 {
		out.Soul, out.SoulVersion = &b.Soul, &b.SoulVersion
	}
	return out
}

func registeredBotsToAPI(bots []registration.Bot) apigen.RegisteredBotList {
	out := apigen.RegisteredBotList{Bots: make([]apigen.RegisteredBot, 0, len(bots))}
	for _, b := range bots {
		out.Bots = append(out.Bots, registeredBotToAPI(b, false))
	}
	return out
}

// mailToAPI renders a registered bot's mail. Its writer is a member of
// the organization the bot is registered with, or the bot, each
// authorized as such when it was written (ADR-0255), so it stands in
// that organization (ADR-0321).
func mailToAPI(m registration.Mail) apigen.BotMail {
	out := apigen.BotMail{
		Id: m.ID, Bot: m.Bot.String(), Person: m.Person.String(), Direction: apigen.BotMailDirection(m.Direction),
		Body: m.Body, CreatedAt: m.CreatedAt, Standing: apigen.BotMailStanding(message.StandingInOrg),
	}
	if m.InReplyTo != "" {
		out.InReplyTo = &m.InReplyTo
	}
	return out
}

func mailListToAPI(mail []registration.Mail) apigen.BotMailList {
	out := apigen.BotMailList{Mail: make([]apigen.BotMail, 0, len(mail))}
	for _, m := range mail {
		out.Mail = append(out.Mail, mailToAPI(m))
	}
	return out
}
