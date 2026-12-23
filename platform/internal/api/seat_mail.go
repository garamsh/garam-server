package api

import (
	"context"
	"errors"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// seatMailTries is how many times a piece is put where its seat stands
// before a bot that comes and goes meanwhile is an error.
const seatMailTries = 3

// SendSeatMail stores mail for the bot in a seat, or for the next one
// where none is in it. A seat whose bot the caller may not write to is
// answered as one that is not there (ADR-0409 decision 3).
func (s *Server) SendSeatMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.mailCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	address := contact.SeatGRN(c.org, slug)
	body := ""
	var out apigen.SeatMail
	for range seatMailTries {
		out, err = s.mailSeat(r, c, address, &body)
		// The bot left, or one came, since the seat was read.
		if !errors.Is(err, seat.ErrOccupied) && !errors.Is(err, registration.ErrNotActive) {
			break
		}
	}
	if errorx.IsKind(err, errorx.KindNotFound) {
		err = seat.ErrNotFound
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// mailSeat stores a piece at a seat as it stands. body is read from the
// request once the caller may write there.
func (s *Server) mailSeat(r *http.Request, c *caller, address grn.GRN, body *string) (apigen.SeatMail, error) {
	bot, err := s.registrations.InSeat(r.Context(), address)
	empty := errorx.IsKind(err, errorx.KindNotFound)
	if err != nil && !empty {
		return apigen.SeatMail{}, err
	}
	if empty {
		err = s.mayLeave(r.Context(), c, address)
	} else {
		err = s.mayMail(r.Context(), c, bot)
	}
	if err != nil {
		return apigen.SeatMail{}, err
	}
	if *body == "" {
		if *body, err = mailBody(r); err != nil {
			return apigen.SeatMail{}, err
		}
	}
	ctx := audit.OnBehalfOf(r.Context(), c.user.OnBehalfOf)
	if empty {
		m, err := s.seats.Leave(ctx, c.org, address, c.user.GRN, *body)
		return seatMailToAPI(m), err
	}
	m, err := s.registrations.Send(ctx, bot, c.user.GRN, *body)
	to := bot.String()
	return apigen.SeatMail{Id: m.ID, Seat: address.String(), Bot: &to, Body: m.Body, CreatedAt: m.CreatedAt}, err
}

// mailCall resolves who writes to a bot: a member, or a bot whose token
// carries the sending (ADR-0409 decision 3).
func (s *Server) mailCall(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.registrations == nil {
		return nil, errorx.New(errorx.KindUnavailable, "registered bots are not configured")
	}
	u, err := s.delegatedOrSession(r)
	if err != nil {
		return nil, err
	}
	return s.reachingCaller(r, orgSlug, u, message.ActionSend)
}

// mayMail refuses unless c may write to bot: a member who may read it, or
// another bot that may read it and message it (ADR-0388). One they may
// not is answered as one that is not there.
func (s *Server) mayMail(ctx context.Context, c *caller, bot grn.GRN) error {
	if err := s.reaches(ctx, c, bot, mailing(c)); err != nil {
		return err
	}
	if c.user.GRN == bot {
		return registration.ErrOwnMail
	}
	return nil
}

// mayLeave refuses unless c may leave mail at an empty seat. The next bot
// is not known, so its organization is asked about, and of a bot that
// writes each team of the seat as well, which the next bot is put in.
func (s *Server) mayLeave(ctx context.Context, c *caller, address grn.GRN) error {
	if s.seats == nil {
		return errNoSeats
	}
	asked := questionsOn(c, c.org, mailing(c))
	// A seat that is not there is said once the question is answered, so
	// that how long a refusal takes tells no address.
	var held seat.Seat
	var missing error
	if isRegisteredBot(c.user) {
		held, missing = s.seats.Get(ctx, c.org, address)
		if missing != nil && !errorx.IsKind(missing, errorx.KindNotFound) {
			return missing
		}
		for _, team := range held.Teams {
			asked = append(asked, questionsOn(c, team.GRN, []string{message.ActionSend})...)
		}
	}
	allowed, err := s.allowsAll(ctx, asked)
	if err != nil {
		return err
	}
	if !allowed {
		return registration.ErrBotNotFound
	}
	return missing
}

// mailing is what is asked of who writes to a bot.
func mailing(c *caller) []string {
	if isRegisteredBot(c.user) {
		return []string{org.ActionBotRead, message.ActionSend}
	}
	return []string{org.ActionBotRead}
}

func (s *Server) reaches(ctx context.Context, c *caller, target grn.GRN, actions []string) error {
	allowed, err := s.allowsEach(ctx, c, target, actions)
	if err != nil {
		return err
	}
	if !allowed {
		return registration.ErrBotNotFound
	}
	return nil
}

func mailBody(r *http.Request) (string, error) {
	var req apigen.BotMailBody
	if err := decodeJSON(r, &req); err != nil {
		return "", err
	}
	return req.Body, registration.ValidateBody(req.Body)
}

// ListMySeatMail answers what the caller wrote that waits at empty seats.
func (s *Server) ListMySeatMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListMySeatMailParams) {
	c, err := s.mailCall(r, orgSlug)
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
	mail, err := s.seats.Left(r.Context(), c.org, c.user.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	mail, next := listfilter.Cut(mail, p, func(m seat.Mail) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	out := apigen.SeatMailList{Mail: make([]apigen.SeatMail, len(mail)), NextPageToken: next}
	for i, m := range mail {
		out.Mail[i] = seatMailToAPI(m)
	}
	writeJSON(w, http.StatusOK, out)
}

// TakeBackSeatMail deletes a piece the caller wrote that waits at a seat.
func (s *Server) TakeBackSeatMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, id apigen.SeatMailID) {
	c, err := s.mailCall(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.seats == nil {
		writeError(w, errNoSeats)
		return
	}
	if err := s.seats.TakeMailBack(r.Context(), c.org, contact.SeatGRN(c.org, slug), c.user.GRN, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func seatMailToAPI(m seat.Mail) apigen.SeatMail {
	return apigen.SeatMail{Id: m.ID, Seat: m.Seat.String(), Waiting: true, Body: m.Body, CreatedAt: m.CreatedAt}
}
