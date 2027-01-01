package api

import (
	"context"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errApplication refuses an application that names a seat and terms, or
// neither.
var errApplication = errorx.New(errorx.KindInvalidArgument, "an application names an open seat and its version, or has the terms of a new one")

// AskForBotSeat asks a member for a bot. Whether the caller may is asked
// before the member is looked at.
func (s *Server) AskForBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatAsk
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	address, err := seatNamed(c, body.Seat)
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := s.memberNamedBy(r, c, body.Member)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.restsOn(r, member); err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayConfirm(r, c, address, body.Rights); err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.seats.Ask(r.Context(), c.org, address, c.user.GRN, member, body.Version, body.Rights)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSeat(w, r, c, http.StatusCreated, asked)
}

// ApproveBotSeat turns an application into a request to its member.
func (s *Server) ApproveBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatApproval
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	address, err := s.seats.SeatOf(r.Context(), c.org, request)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayConfirm(r, c, address, body.Rights); err != nil {
		writeError(w, err)
		return
	}
	approved, err := s.seats.Approve(r.Context(), c.org, c.user.GRN, request, body.Version, body.Rights)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSeat(w, r, c, http.StatusOK, approved)
}

// TakeBackBotSeat ends a request that waits for its member.
func (s *Server) TakeBackBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID, params apigen.TakeBackBotSeatParams) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	s.endRequest(w, r, c, func(ctx context.Context) error {
		return s.seats.TakeBack(ctx, c.org, c.user.GRN, request, params.Version)
	})
}

// DeclineBotSeatApplication ends an application by the organization.
func (s *Server) DeclineBotSeatApplication(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatTermsAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	s.endRequest(w, r, c, func(ctx context.Context) error {
		return s.seats.DeclineApplication(ctx, c.org, c.user.GRN, request, body.Version)
	})
}

// DeclineBotSeat ends a request by the member it names.
func (s *Server) DeclineBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID) {
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatTermsAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	s.endRequest(w, r, c, func(ctx context.Context) error {
		return s.seats.Decline(ctx, c.org, c.user.GRN, request, body.Version)
	})
}

// WithdrawBotSeatApplication ends an application by who applied.
func (s *Server) WithdrawBotSeatApplication(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID, params apigen.WithdrawBotSeatApplicationParams) {
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	s.endRequest(w, r, c, func(ctx context.Context) error {
		return s.seats.Withdraw(ctx, c.org, c.user.GRN, request, params.Version)
	})
}

func (s *Server) endRequest(w http.ResponseWriter, r *http.Request, c *caller, step func(context.Context) error) {
	if err := s.seatStep(r, c, step); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ApplyForBotSeat applies for an open seat, or for a new one with the
// member's own terms.
func (s *Server) ApplyForBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatApplication
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var applied seat.Mine
	switch {
	case body.Terms != nil && body.Seat == nil && body.Version == nil:
		applied, err = s.seats.ApplyNew(r.Context(), c.org, c.user.GRN, termsOf(*body.Terms))
	case body.Terms == nil && body.Seat != nil && body.Version != nil:
		var address grn.GRN
		if address, err = seatNamed(c, *body.Seat); err == nil {
			applied, err = s.seats.Apply(r.Context(), c.org, address, c.user.GRN, *body.Version)
		}
	default:
		err = errApplication
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeMine(w, r, c, http.StatusCreated, applied)
}

// AcceptBotSeat fills a seat with a bot of the caller's on one PC. What
// was confirmed with the request is asked again of who confirmed it. The
// roles among it are policies of theirs, which the policy service is told
// once it has the bot.
func (s *Server) AcceptBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, request apigen.SeatRequestID) {
	c, err := s.seatCall(r, s.manager, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatAcceptance
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	a := seat.Acceptance{
		Version: body.Version, PC: seat.PC{ID: body.Pc.Id, Name: body.Pc.Name}, Isolation: registration.Isolation(body.Isolation),
	}
	if body.Ai != nil {
		if a.AI, err = aiOf(*body.Ai); err != nil {
			writeError(w, err)
			return
		}
	}
	confirmed, by, err := s.seats.Confirmed(r.Context(), c.org, c.user.GRN, request)
	if err != nil {
		writeError(w, err)
		return
	}
	if len(confirmed) > 0 {
		if err := s.restsOnRights(r, confirmed, by); err != nil {
			writeError(w, err)
			return
		}
	}
	may, err := s.givable(r.Context(), c.org, by, confirmed)
	if err != nil {
		writeError(w, err)
		return
	}
	for i, right := range confirmed {
		if may[i] {
			a.May = append(a.May, right.ID)
		}
	}
	var filled seat.Mine
	err = s.seatStep(r, c, func(ctx context.Context) error {
		filled, err = s.seats.Accept(ctx, c.org, c.user.GRN, request, a)
		return err
	})
	if err == nil && filled.State == seat.MyFilled {
		err = s.tellRolesOf(r.Context(), filled.Bot)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeMine(w, r, c, http.StatusOK, filled)
}

// AcceptBotSeatTerms has the caller's bot run with a seat's last terms.
func (s *Server) AcceptBotSeatTerms(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	s.answerTerms(w, r, orgSlug, slug, true)
}

// DeclineBotSeatTerms leaves the caller's bot with the terms it has.
func (s *Server) DeclineBotSeatTerms(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	s.answerTerms(w, r, orgSlug, slug, false)
}

func (s *Server) answerTerms(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, accepts bool) {
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatTermsAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	answered, err := s.seats.AnswerTerms(r.Context(), c.org, contact.SeatGRN(c.org, slug), c.user.GRN, body.Version, accepts)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeMine(w, r, c, http.StatusOK, answered)
}

// MoveBotSeat records the PC the caller's bot runs on.
func (s *Server) MoveBotSeat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatMove
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	bot, err := seatedBot(c, body.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	from := ""
	if body.From != nil {
		from = *body.From
	}
	moved, err := s.seats.MoveTo(r.Context(), c.org, contact.SeatGRN(c.org, slug), c.user.GRN, bot, from, seat.PC{ID: body.Pc.Id, Name: body.Pc.Name})
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeMine(w, r, c, http.StatusOK, moved)
}

// ListMyBotSeats answers what waits on the signed-in person and their
// bots in seats, in every organization, and an error rather than a
// shorter list.
func (s *Server) ListMyBotSeats(w http.ResponseWriter, r *http.Request, params apigen.ListMyBotSeatsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.seats == nil {
		writeError(w, errNoSeats)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	mine, err := s.seats.Mine(r.Context(), u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	mine, next := listfilter.Cut(mine, p, seat.Mine.Cursor)
	views, err := s.mineViews(r.Context(), u, mine)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.MyBotSeatList{Seats: views, NextPageToken: next})
}

func (s *Server) writeMine(w http.ResponseWriter, r *http.Request, c *caller, status int, m seat.Mine) {
	views, err := s.mineViews(r.Context(), c.user, []seat.Mine{m})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, views[0])
}

// mineViews renders seats for the member they are answered to.
func (s *Server) mineViews(ctx context.Context, u *user.User, mine []seat.Mine) ([]apigen.MyBotSeat, error) {
	teams, keepers := map[grn.GRN][]seat.Named{}, map[grn.GRN][]*seat.Named{}
	for _, m := range mine {
		of := m.Organization.GRN
		teams[of], keepers[of] = append(teams[of], m.Teams...), append(keepers[of], m.Keeper)
	}
	sights := map[grn.GRN]seatSight{}
	for of := range teams {
		sight, err := s.see(ctx, u, of, teams[of], keepers[of])
		if err != nil {
			return nil, err
		}
		sights[of] = sight
	}
	out := make([]apigen.MyBotSeat, len(mine))
	for i, m := range mine {
		sight := sights[m.Organization.GRN]
		out[i] = apigen.MyBotSeat{
			Organization: contactName(m.Organization), Seat: m.Seat.String(), State: apigen.MyBotSeatState(m.State),
			Terms: versionToAPI(m.Last), Keeper: sight.keeper(m.Keeper),
		}
		if m.State != seat.MyRemoved {
			readable := sight.readable(m.Teams)
			out[i].Teams = &readable
		}
		if m.Accepted != nil {
			accepted := versionToAPI(*m.Accepted)
			out[i].AcceptedTerms = &accepted
		}
		if m.Declined != 0 {
			out[i].DeclinedVersion = &m.Declined
		}
		if m.Request != nil {
			out[i].Request = seatRequestToAPI(*m.Request)
		}
		if !m.Bot.IsZero() {
			bot := m.Bot.String()
			out[i].Bot = &bot
		}
		if !m.Bot.IsZero() && m.State != seat.MyRemoved && s.skills != nil {
			waiting, err := s.skillsWaiting(ctx, m.Organization.GRN, m.Bot)
			if err != nil {
				return nil, err
			}
			out[i].SkillsWaiting = &waiting
		}
		if m.PC != nil {
			out[i].Pc = &apigen.BotSeatPC{Id: m.PC.ID, Name: m.PC.Name}
		}
		if !m.Since.IsZero() {
			out[i].Since = &m.Since
		}
		if !m.RemovedAt.IsZero() {
			out[i].RemovedAt = &m.RemovedAt
		}
	}
	return out, nil
}

func versionToAPI(v seat.Version) apigen.BotSeatVersion {
	out := apigen.BotSeatVersion{Version: v.Number, Name: v.Name, Job: v.Job, At: v.At}
	if v.Hidden {
		out.InstructionsHidden = &v.Hidden
		return out
	}
	if v.Unreadable {
		return out
	}
	out.Instructions = &v.Instructions
	return out
}

// seatNamed reads the address of a seat of the caller's organization.
func seatNamed(c *caller, text string) (grn.GRN, error) {
	address, err := grn.Parse(text)
	if err != nil || address != contact.SeatGRN(c.org, address.Identifier) {
		return grn.GRN{}, seat.ErrNotFound
	}
	return address, nil
}
