package api

import (
	"context"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// memberPCNotice is what the organization reads beside every
// registered bot, which runs on its owner's PC (ADR-0251, garam
// ADR-0335): the PC's owner and their personal bot can open it, which
// the organization is told before it accepts and not afterwards.
const memberPCNotice = "runs on a member PC; the PC owner and their personal bot can open it"

// WithRegistrations gives the server the store of the personal bots
// members register with organizations, and their mail (ADR-0251). A
// server without it answers those routes unavailable.
func (s *Server) WithRegistrations(store registration.Store) *Server {
	s.registrations = store
	return s
}

// registrationCall is what a registration route reads before it acts:
// the signed-in person as by reads them, who must be a member of the
// organization. What else the route needs is its own check.
func (s *Server) registrationCall(r *http.Request, by asker, orgSlug apigen.Org) (*caller, error) {
	if s.registrations == nil {
		return nil, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	u, err := by(r)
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

// registrationOn reads the registration the path names and asks the
// policy service whether the caller may take action on its bot. Whom it
// allows is the organization's policy alone: the member who registered
// the bot holds the owner role on it, and an organization's roles reach
// it as they reach any of its bots (ADR-0351). To a caller it denies,
// the registration is not found.
func (s *Server) registrationOn(r *http.Request, c *caller, slug apigen.RegisteredBotSlug, action string) (*registration.Bot, error) {
	b, err := s.registrationOf(r.Context(), c, slug)
	if err != nil {
		return nil, err
	}
	allowed, err := s.allows(r, c, b.GRN, action)
	if err != nil {
		return nil, err
	}
	if !allowed {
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
		Name: o.Name, Soul: o.Soul, Isolation: registration.Isolation(o.Isolation),
	}
}

// RequestBotRegistration records a member's offer of a personal bot,
// by its SOUL alone.
func (s *Server) RequestBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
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
	// The member is the bot's owner from here, which the owner link
	// says: the answer waits for it, so their next question about the
	// bot is decided on it (ADR-0351).
	if err := s.awaitMarks(r.Context(), c.org.String(), botMarks(b.GRN)...); err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusCreated, b)
}

// ListRegisteredBots answers the organization's active registered bots
// with their owners and their isolation.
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
	s.writeRegisteredBots(w, r, bots)
}

// ListBotRegistrations answers the registrations whose bot the caller
// holds iam:bot.register on: every one to a holder of it in the
// organization, and to a member the ones they registered, whose owner
// role holds it (ADR-0351).
func (s *Server) ListBotRegistrations(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.registrations.ListAll(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err = visible(s, r, c, org.ActionBotRegister, bots, func(b registration.Bot) grn.GRN { return b.GRN })
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBots(w, r, bots)
}

// reasonUpdateNeeded is the reason of an answer this version of the app
// cannot act on.
const reasonUpdateNeeded = "app.update_needed"

// goneRegistration is the 410 of GetBotRegistration.
type goneRegistration struct {
	apigen.Error
	// RegistrationState is `ended` for a caller who may read the ended
	// registration, and absent for everyone else.
	RegistrationState string `json:"registration_state,omitempty"`
}

// GetBotRegistration answers a requested or active registration with its
// SOUL to a holder of iam:bot.register on its bot. Where there is none to
// answer, because it is missing, the policy refuses the caller or it
// ended, the answer is 410, never a 404 or the state `ended`: the desktop
// of 0.1.0 deletes its bot on either. The 410s differ only in
// registration_state, so none tells a refused caller that a registration
// is there.
func (s *Server) GetBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		writeRegistrationReadError(w, err)
		return
	}
	b, err := s.registrationOn(r, c, bot, org.ActionBotRegister)
	if err != nil {
		writeRegistrationReadError(w, err)
		return
	}
	if b.State == registration.StateEnded {
		writeRegistrationGone(w, registration.StateEnded)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, *b)
}

// writeRegistrationReadError answers err as every route does, except
// that not found is the 410 that says no state.
func writeRegistrationReadError(w http.ResponseWriter, err error) {
	if !errorx.IsKind(err, errorx.KindNotFound) {
		writeError(w, err)
		return
	}
	if recorder, ok := w.(causeRecorder); ok {
		recorder.RecordCause(err)
	}
	writeRegistrationGone(w, "")
}

func writeRegistrationGone(w http.ResponseWriter, state registration.State) {
	detail := "there is no registration this app can read; update the app"
	reason := reasonUpdateNeeded
	body := goneRegistration{Error: apigen.Error{
		Type:   problemType,
		Title:  http.StatusText(http.StatusGone),
		Status: http.StatusGone,
		Detail: &detail,
		Kind:   errorx.KindFailedPrecondition.String(),
		Reason: &reason,
	}, RegistrationState: string(state)}
	if pather, ok := w.(requestPather); ok {
		instance := pather.RequestPath()
		body.Instance = &instance
	}
	writeProblem(w, http.StatusGone, body)
}

// ReviseBotSoul replaces the SOUL of a requested registration, for a
// holder of iam:bot.pc-host on its bot, which its owner is.
func (s *Server) ReviseBotSoul(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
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
	b, err := s.registrationOn(r, c, bot, org.ActionBotPcHost)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.ReviseSoul(r.Context(), b.GRN, req.Soul)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, updated)
}

// ApproveBotRegistration accepts a member's offer, as the SOUL
// version the administrator read.
func (s *Server) ApproveBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.manager, orgSlug)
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
	if err := s.restsOn(r, b.GRN, b.Owner); err != nil {
		writeError(w, err)
		return
	}
	approved, err := s.registrations.Approve(r.Context(), b.GRN, req.SoulVersion)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), c.org.String(), botMarks(b.GRN)...); err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, approved)
}

// EndBotRegistration ends a registration, which the organization keeps
// with its mail, for a holder of iam:bot.register on its bot: its owner
// stops it, and so does an administrator.
func (s *Server) EndBotRegistration(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.manager, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOn(r, c, bot, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.registrations.End(r.Context(), b.GRN); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitMarks(r.Context(), c.org.String(), botMarks(b.GRN)...); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// SetBotIsolation records the isolation the owner's desktop reports,
// for a holder of iam:bot.pc-host on the bot. It never refuses a bot.
func (s *Server) SetBotIsolation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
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
	b, err := s.registrationOn(r, c, bot, org.ActionBotPcHost)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.SetIsolation(r.Context(), b.GRN, isolation)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, updated)
}

// SetBotAI records which AI the owner's desktop says runs the bot,
// for a holder of iam:bot.pc-host on the bot.
func (s *Server) SetBotAI(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotAIBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	ai, err := aiOf(req)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOn(r, c, bot, org.ActionBotPcHost)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.SetAI(r.Context(), b.GRN, *ai)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, updated)
}

// SetBotLook records how the owner's desktop draws the bot, for a
// holder of iam:bot.pc-host on the bot.
func (s *Server) SetBotLook(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.BotLook
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	look, err := lookFromAPI(&req)
	if err == nil {
		err = look.Check()
	}
	// A body with no colour is no look, and none cannot be told.
	if err == nil && look.IsZero() {
		err = botlook.ErrInvalid
	}
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.registrationOn(r, c, bot, org.ActionBotPcHost)
	if err != nil {
		writeError(w, err)
		return
	}
	updated, err := s.registrations.SetLook(r.Context(), b.GRN, look)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeRegisteredBot(w, r, http.StatusOK, updated)
}

// aiOf reads which AI a PC says runs a bot. A member sent empty is
// refused as the interface's minimum length asks; one omitted is not
// known.
func aiOf(body apigen.BotAIBody) (*registration.AI, error) {
	if (body.Company != nil && *body.Company == "") || (body.Model != nil && *body.Model == "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "a company or a model sent holds at least one character")
	}
	ai := &registration.AI{Engine: body.Engine}
	if body.Company != nil {
		ai.Company = *body.Company
	}
	if body.Model != nil {
		ai.Model = *body.Model
	}
	return ai, registration.ValidateAI(*ai)
}

// toldAIToAPI renders which AI a PC said runs a bot, nil where none did.
func toldAIToAPI(told *registration.ToldAI) *apigen.BotAI {
	if told == nil {
		return nil
	}
	out := aiToAPI(told.Engine, told.Company, told.Model, apigen.BotAIReportedByPC)
	out.ReportedAt = &told.At
	return out
}

// SendRegisteredBotMail stores mail for a bot of the organization,
// registered with it or declared on one of its clusters, as mailBot
// says. It wakes nothing, and only the bot reads it (ADR-0255).
func (s *Server) SendRegisteredBotMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	m, err := s.mailBot(r, orgSlug, registration.NewBotGRN(orgGRN(orgSlug), bot))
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

// writeRegisteredBot answers b with its SOUL.
func (s *Server) writeRegisteredBot(w http.ResponseWriter, r *http.Request, status int, b registration.Bot) {
	since, err := s.runsBegunSince(r.Context(), b)
	if err != nil {
		writeError(w, err)
		return
	}
	out := registeredBotToAPI(b, since)
	if b.SoulVersion > 0 {
		soul, err := s.registrations.Soul(r.Context(), b.GRN)
		if err != nil {
			writeError(w, err)
			return
		}
		out.Soul, out.SoulVersion = &soul.Text, &soul.Version
	}
	writeJSON(w, status, out)
}

func (s *Server) writeRegisteredBots(w http.ResponseWriter, r *http.Request, bots []registration.Bot) {
	since, err := s.runsBegunSince(r.Context(), bots...)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, registeredBotsToAPI(bots, since))
}

// runsBegunSince answers since when each of the bots had a run begun by
// its owner (ADR-0475 decision 3).
func (s *Server) runsBegunSince(ctx context.Context, bots ...registration.Bot) (map[grn.GRN]time.Time, error) {
	if s.runs == nil || len(bots) == 0 {
		return nil, nil
	}
	names := make([]grn.GRN, 0, len(bots))
	for _, b := range bots {
		names = append(names, b.GRN)
	}
	return s.runs.Since(ctx, names)
}

func registeredBotToAPI(b registration.Bot, since map[grn.GRN]time.Time) apigen.RegisteredBot {
	out := apigen.RegisteredBot{
		Grn: b.GRN.String(), Name: b.Name,
		State:     apigen.RegisteredBotState(b.State),
		CreatedAt: b.CreatedAt,
	}
	out.Owner.Grn, out.Owner.Name = b.Owner.String(), b.OwnerName
	notice := memberPCNotice
	out.Notice = &notice
	out.Look = lookToAPI(b.Look)
	if b.Seat != "" {
		out.Seat = &b.Seat
	}
	if b.Isolation != "" {
		isolation := apigen.BotIsolation(b.Isolation)
		out.Isolation = &isolation
	}
	if at, ok := since[b.GRN]; ok {
		out.NamesRunsSince = &at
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
	out.Ai = toldAIToAPI(b.AI)
	return out
}

func registeredBotsToAPI(bots []registration.Bot, since map[grn.GRN]time.Time) apigen.RegisteredBotList {
	out := apigen.RegisteredBotList{Bots: make([]apigen.RegisteredBot, 0, len(bots))}
	for _, b := range bots {
		out.Bots = append(out.Bots, registeredBotToAPI(b, since))
	}
	return out
}

// mailToAPI renders a bot's mail. Its writer is a member or a bot of the
// organization the bot is of, or the bot itself, each
// authorized as such when it was written (ADR-0255), so it stands in
// that organization (ADR-0321).
func mailToAPI(m registration.Mail) apigen.BotMail {
	out := apigen.BotMail{
		Id: m.ID, Bot: m.Bot.String(), Person: m.Person.String(), Direction: apigen.BotMailDirection(m.Direction),
		Body: m.Body, CreatedAt: m.CreatedAt, Standing: apigen.BotMailStanding(message.StandingInOrg),
		Outside: &m.Outside,
	}
	if m.InReplyTo != "" {
		out.InReplyTo = &m.InReplyTo
	}
	return out
}

// mailboxToAPI renders a message of a bot's mailbox as its mail.
func mailboxToAPI(m *message.Message) apigen.BotMail {
	return apigen.BotMail{
		Id: string(m.ID), Bot: m.Recipient.String(), Person: m.Sender.String(), Direction: apigen.BotMailDirection(registration.DirectionIn),
		Body: m.Body, CreatedAt: m.CreatedAt, Standing: apigen.BotMailStanding(m.Standing()),
		Outside: &m.Outside,
	}
}

func mailListToAPI(mail []registration.Mail) apigen.BotMailList {
	out := apigen.BotMailList{Mail: make([]apigen.BotMail, 0, len(mail))}
	for _, m := range mail {
		out.Mail = append(out.Mail, mailToAPI(m))
	}
	return out
}
