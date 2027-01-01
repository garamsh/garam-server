package postgres

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Ask implements seat.Store.
func (s *Store) Ask(ctx context.Context, org, address, by, member grn.GRN, version int, rights []string) (out seat.Seat, err error) {
	err = s.step(ctx, org, func(t step) error {
		id, err := t.begin(ctx, seat.Ask, address, by, member, version)
		if err != nil {
			return err
		}
		if err := t.confirm(ctx, address.String(), id, rights); err != nil {
			return err
		}
		out, err = get(ctx, t.q, t.keys, org, address.String())
		return err
	})
	return out, err
}

// Apply implements seat.Store.
func (s *Store) Apply(ctx context.Context, org, address, member grn.GRN, version int) (out seat.Mine, err error) {
	err = s.step(ctx, org, func(t step) error {
		id, err := t.begin(ctx, seat.Apply, address, member, member, version)
		if err != nil {
			return err
		}
		out, err = mineOf(ctx, t.q, t.keys, member, id)
		return err
	})
	return out, err
}

// begin opens a request or an application for an open seat.
func (t step) begin(ctx context.Context, what seat.Step, address, by, member grn.GRN, version int) (string, error) {
	held, err := t.seat(ctx, address.String())
	if err != nil {
		return "", err
	}
	to, err := seat.After(seat.State(held.State), held.Provisional, what)
	if err != nil {
		return "", err
	}
	if int(held.Version) != version {
		return "", seat.ErrChanged
	}
	if err := t.room(ctx, member); err != nil {
		return "", err
	}
	if err := t.leave(ctx, held.Grn, to); err != nil {
		return "", err
	}
	if what == seat.Ask {
		return t.open(ctx, seat.ByOrganization, "asked", by, db.OpenRequestParams{
			SeatGrn: held.Grn, MemberGrn: member.String(), Version: held.Version, ByGrn: text(by.String()),
		})
	}
	return t.open(ctx, seat.ByMember, "applied", by, db.OpenRequestParams{
		SeatGrn: held.Grn, MemberGrn: member.String(), Version: held.Version,
	})
}

// room holds that member may have one more bot, request or application.
func (t step) room(ctx context.Context, member grn.GRN) error {
	if err := t.member(ctx, member); err != nil {
		return err
	}
	return registrationpg.Room(ctx, t.tx, t.org, member)
}

// open writes a live request and that it was made.
func (t step) open(ctx context.Context, by seat.Side, what string, who grn.GRN, p db.OpenRequestParams) (string, error) {
	p.Began = string(by)
	id, err := t.q.OpenRequest(ctx, p)
	if err != nil {
		return "", pgxerr.Classify(err, "open request", nil, nil)
	}
	return id, t.move(ctx, db.MoveParams{
		SeatGrn: p.SeatGrn, What: what, Version: number(p.Version), RequestID: text(id), BotGrn: p.BotGrn,
	}, who)
}

// ApplyNew implements seat.Store.
func (s *Store) ApplyNew(ctx context.Context, org, member grn.GRN, terms seat.Terms) (out seat.Mine, err error) {
	if err := seat.ValidateTerms(terms); err != nil {
		return out, err
	}
	err = s.step(ctx, org, func(t step) error {
		if err := t.room(ctx, member); err != nil {
			return err
		}
		address, err := t.make(ctx, member, terms, db.InsertSeatParams{State: string(seat.Applied), Provisional: true})
		if err != nil {
			return err
		}
		id, err := t.open(ctx, seat.ByMember, "applied", member, db.OpenRequestParams{
			SeatGrn: address, MemberGrn: member.String(), Version: 1,
		})
		if err != nil {
			return err
		}
		out, err = mineOf(ctx, t.q, t.keys, member, id)
		return err
	})
	return out, err
}

// Approve implements seat.Store.
func (s *Store) Approve(ctx context.Context, org, by grn.GRN, request string, version int, rights []string) (out seat.Seat, err error) {
	err = s.step(ctx, org, func(t step) error {
		q, held, err := t.request(ctx, request, seat.ByMember, grn.GRN{}, version)
		if err != nil {
			return err
		}
		if _, err := seat.After(seat.State(held.State), held.Provisional, seat.Approve); err != nil {
			return err
		}
		member, err := grn.Parse(q.MemberGrn)
		if err != nil {
			return errorx.Wrap(err, "parse member", errorx.KindInternal)
		}
		if err := t.member(ctx, member); err != nil {
			return err
		}
		if held.Provisional {
			if err := t.place(ctx, false); err != nil {
				return err
			}
		}
		if err := t.end(ctx, q, "approved"); err != nil {
			return err
		}
		if err := t.q.AgreeTo(ctx, db.AgreeToParams{KeeperGrn: text(by.String()), Grn: held.Grn}); err != nil {
			return pgxerr.Classify(err, "agree to the seat", nil, nil)
		}
		id, err := t.open(ctx, seat.ByOrganization, "approved", by, db.OpenRequestParams{
			SeatGrn: held.Grn, MemberGrn: q.MemberGrn, Version: q.Version, ByGrn: text(by.String()), BotGrn: q.BotGrn,
		})
		if err != nil {
			return err
		}
		if err := t.confirm(ctx, held.Grn, id, rights); err != nil {
			return err
		}
		out, err = get(ctx, t.q, t.keys, org, held.Grn)
		return err
	})
	return out, err
}

func (t step) end(ctx context.Context, q db.BotSeatRequest, as string) error {
	return pgxerr.Classify(t.q.EndRequest(ctx, db.EndRequestParams{EndedAs: text(as), ID: q.ID}), "end request", nil, nil)
}

// TakeBack implements seat.Store.
func (s *Store) TakeBack(ctx context.Context, org, by grn.GRN, request string, version int) error {
	return s.over(ctx, org, seat.TakeBack, by, grn.GRN{}, request, version)
}

// Decline implements seat.Store.
func (s *Store) Decline(ctx context.Context, org, member grn.GRN, request string, version int) error {
	return s.over(ctx, org, seat.Decline, member, member, request, version)
}

// Withdraw implements seat.Store.
func (s *Store) Withdraw(ctx context.Context, org, member grn.GRN, request string, version int) error {
	return s.over(ctx, org, seat.Withdraw, member, member, request, version)
}

// DeclineApplication implements seat.Store.
func (s *Store) DeclineApplication(ctx context.Context, org, by grn.GRN, request string, version int) error {
	return s.over(ctx, org, seat.DeclineApplication, by, grn.GRN{}, request, version)
}

// over ends a live request without a bot. member is as request has it.
func (s *Store) over(ctx context.Context, org grn.GRN, what seat.Step, by, member grn.GRN, request string, version int) error {
	side, as := seat.ByOrganization, "declined"
	if what == seat.Withdraw || what == seat.DeclineApplication {
		side = seat.ByMember
	}
	if what == seat.Withdraw || what == seat.TakeBack {
		as = "taken_back"
	}
	return s.step(ctx, org, func(t step) error {
		q, held, err := t.request(ctx, request, side, member, version)
		if err != nil {
			return err
		}
		if !member.IsZero() {
			if err := t.member(ctx, member); err != nil {
				return err
			}
		}
		to, err := seat.After(seat.State(held.State), held.Provisional, what)
		if err != nil {
			return err
		}
		if err := t.end(ctx, q, as); err != nil {
			return err
		}
		if err := t.move(ctx, db.MoveParams{
			SeatGrn: held.Grn, What: as, Version: number(q.Version), RequestID: text(q.ID), BotGrn: q.BotGrn,
		}, by); err != nil {
			return err
		}
		if what == seat.Decline {
			if err := t.tellDeclined(ctx, held.Grn, q.MemberGrn); err != nil {
				return err
			}
		}
		if err := t.leave(ctx, held.Grn, to); err != nil {
			return err
		}
		return t.endRegistration(ctx, q.BotGrn)
	})
}

// tellDeclined tells who answers for a seat that member declined it.
func (t step) tellDeclined(ctx context.Context, address, member string) error {
	seatGRN, err := parse(address)
	if err != nil {
		return err
	}
	told, err := t.q.DeclinedToTell(ctx, db.DeclinedToTellParams{SeatGrn: address, MemberGrn: member})
	if err != nil {
		return pgxerr.Classify(err, "read who answers for the seat", nil, nil)
	}
	for _, who := range told {
		if err := tell(ctx, t.q, t.keys, seatGRN, who.UserGrn, seat.Declined(who.Nickname, who.Seat)); err != nil {
			return err
		}
	}
	return nil
}

// Accept implements seat.Store.
func (s *Store) Accept(ctx context.Context, org, member grn.GRN, request string, a seat.Acceptance) (out seat.Mine, err error) {
	if err := errors.Join(seat.ValidatePC(a.PC), registration.ValidateIsolation(a.Isolation)); err != nil {
		return out, err
	}
	if a.AI != nil {
		if err := registration.ValidateAI(*a.AI); err != nil {
			return out, err
		}
	}
	err = s.step(ctx, org, func(t step) error {
		if err := t.member(ctx, member); err != nil {
			return err
		}
		q, _, err := t.anyRequest(ctx, request, member)
		if err != nil {
			return err
		}
		bot := q.BotGrn.String
		if q.EndedAs.String != "accepted" || q.PcID.String != a.PC.ID || int(q.Version) != a.Version {
			if bot, err = t.fill(ctx, member, request, a); err != nil {
				return err
			}
		}
		out, err = mineOf(ctx, t.q, t.keys, member, bot)
		return err
	})
	return out, err
}

// fill puts a bot of member's in the seat a request is for, and answers
// its GRN.
func (t step) fill(ctx context.Context, member grn.GRN, request string, a seat.Acceptance) (string, error) {
	q, held, err := t.request(ctx, request, seat.ByOrganization, member, a.Version)
	if err != nil {
		return "", err
	}
	if _, err := seat.After(seat.State(held.State), held.Provisional, seat.Accept); err != nil {
		return "", err
	}
	terms, err := t.seatedTerms(ctx, held)
	if err != nil {
		return "", err
	}
	address, err := grn.Parse(held.Grn)
	if err != nil {
		return "", errorx.Wrap(err, "parse seat", errorx.KindInternal)
	}
	in := registrationpg.Seated{
		Organization: t.org, Owner: member, Seat: address, Terms: terms, Isolation: a.Isolation, AI: a.AI,
	}
	if q.BotGrn.Valid {
		if in.Bot, err = grn.Parse(q.BotGrn.String); err != nil {
			return "", errorx.Wrap(err, "parse bot", errorx.KindInternal)
		}
	}
	// The request is over before the registration changes, so that one an
	// application of before is finds nothing to follow.
	if err := t.end(ctx, q, "accepted"); err != nil {
		return "", err
	}
	bot, err := registrationpg.Seat(ctx, t.tx, t.keys, in)
	if err != nil {
		return "", err
	}
	if err := t.q.RecordAcceptance(ctx, db.RecordAcceptanceParams{BotGrn: text(bot.String()), PcID: text(a.PC.ID), ID: q.ID}); err != nil {
		return "", pgxerr.Classify(err, "record acceptance", nil, nil)
	}
	if err := t.q.Fill(ctx, db.FillParams{BotGrn: text(bot.String()), PcID: text(a.PC.ID), PcName: text(a.PC.Name), Grn: held.Grn}); err != nil {
		return "", pgxerr.Classify(err, "fill seat", nil, nil)
	}
	if err := t.give(ctx, q, bot, a.May); err != nil {
		return "", err
	}
	return bot.String(), t.move(ctx, db.MoveParams{
		SeatGrn: held.Grn, What: "accepted", Version: number(q.Version), RequestID: text(q.ID), BotGrn: text(bot.String()),
	}, member)
}

// seatedTerms reads the terms a seat stands at, as its bot is registered
// with them.
func (t step) seatedTerms(ctx context.Context, held db.BotSeat) (registrationpg.SeatedTerms, error) {
	terms, err := t.q.Terms(ctx, db.TermsParams{SeatGrn: held.Grn, Version: held.Version})
	if err != nil {
		return registrationpg.SeatedTerms{}, pgxerr.Classify(err, "read terms", nil, nil)
	}
	told, err := instructions(ctx, t.keys, t.org, terms)
	if err != nil {
		return registrationpg.SeatedTerms{}, err
	}
	return registrationpg.SeatedTerms{Version: int(terms.Version), Name: terms.Name, Job: terms.Job, Soul: told}, nil
}

// owned holds a filled seat whose bot is member's, for a step only its
// owner takes.
func (t step) owned(ctx context.Context, address, member grn.GRN, what seat.Step) (db.BotSeat, grn.GRN, error) {
	held, err := t.seat(ctx, address.String())
	if err != nil {
		return held, grn.GRN{}, err
	}
	if err := t.member(ctx, member); err != nil {
		return held, grn.GRN{}, err
	}
	if _, err := seat.After(seat.State(held.State), held.Provisional, what); err != nil {
		return held, grn.GRN{}, err
	}
	owner, err := t.q.OwnerOf(ctx, held.BotGrn.String)
	if err != nil {
		return held, grn.GRN{}, pgxerr.Classify(err, "read owner", nil, nil)
	}
	if owner != member.String() {
		return held, grn.GRN{}, seat.ErrNotOwner
	}
	bot, err := grn.Parse(held.BotGrn.String)
	if err != nil {
		return held, grn.GRN{}, errorx.Wrap(err, "parse bot", errorx.KindInternal)
	}
	return held, bot, nil
}

// AnswerTerms implements seat.Store.
func (s *Store) AnswerTerms(ctx context.Context, org, address, member grn.GRN, version int, accepts bool) (out seat.Mine, err error) {
	err = s.step(ctx, org, func(t step) error {
		held, bot, err := t.owned(ctx, address, member, seat.AnswerTerms)
		if err != nil {
			return err
		}
		if int(held.Version) != version {
			return seat.ErrChanged
		}
		accepted := held.AcceptedVersion.Int32 == held.Version
		switch {
		case accepts && !accepted:
			err = t.accept(ctx, held, bot, member)
		case !accepts && accepted:
			return seat.ErrState
		case !accepts && held.DeclinedVersion.Int32 != held.Version:
			err = t.decline(ctx, held, member)
		}
		if err != nil {
			return err
		}
		out, err = mineOf(ctx, t.q, t.keys, member, bot.String())
		return err
	})
	return out, err
}

func (t step) accept(ctx context.Context, held db.BotSeat, bot, member grn.GRN) error {
	terms, err := t.seatedTerms(ctx, held)
	if err != nil {
		return err
	}
	if err := t.q.AcceptTerms(ctx, held.Grn); err != nil {
		return pgxerr.Classify(err, "accept terms", nil, nil)
	}
	if err := registrationpg.Retell(ctx, t.tx, t.keys, bot, terms); err != nil {
		return err
	}
	return t.move(ctx, db.MoveParams{SeatGrn: held.Grn, What: "terms_accepted", Version: number(held.Version), BotGrn: held.BotGrn}, member)
}

func (t step) decline(ctx context.Context, held db.BotSeat, member grn.GRN) error {
	if err := t.q.DeclineTerms(ctx, held.Grn); err != nil {
		return pgxerr.Classify(err, "decline terms", nil, nil)
	}
	return t.move(ctx, db.MoveParams{SeatGrn: held.Grn, What: "terms_declined", Version: number(held.Version), BotGrn: held.BotGrn}, member)
}

// MoveTo implements seat.Store.
func (s *Store) MoveTo(ctx context.Context, org, address, member, bot grn.GRN, from string, pc seat.PC) (out seat.Mine, err error) {
	if err := seat.ValidatePC(pc); err != nil {
		return out, err
	}
	err = s.step(ctx, org, func(t step) error {
		held, in, err := t.owned(ctx, address, member, seat.MovePC)
		if err != nil {
			return err
		}
		if in.String() != bot.String() {
			return seat.ErrChanged
		}
		if held.PcID.String != pc.ID {
			if held.PcID.String != from {
				return seat.ErrChanged
			}
			if err := t.q.SetPC(ctx, db.SetPCParams{PcID: text(pc.ID), PcName: text(pc.Name), Grn: held.Grn}); err != nil {
				return pgxerr.Classify(err, "write PC", nil, nil)
			}
			if err := t.move(ctx, db.MoveParams{SeatGrn: held.Grn, What: "pc_changed", BotGrn: held.BotGrn}, member); err != nil {
				return err
			}
		}
		out, err = mineOf(ctx, t.q, t.keys, member, bot.String())
		return err
	})
	return out, err
}

// Remove implements seat.Store.
func (s *Store) Remove(ctx context.Context, org, address, by, bot grn.GRN) error {
	return s.step(ctx, org, func(t step) error {
		held, err := t.seat(ctx, address.String())
		if err != nil {
			return err
		}
		if held.BotGrn.String != bot.String() {
			left, err := t.q.LeftSeat(ctx, db.LeftSeatParams{BotGrn: bot.String(), SeatGrn: held.Grn})
			if err != nil {
				return pgxerr.Classify(err, "read who left the seat", nil, nil)
			}
			if left && !held.BotGrn.Valid {
				return nil
			}
			return seat.ErrChanged
		}
		if _, err := seat.After(seat.State(held.State), held.Provisional, seat.Remove); err != nil {
			return err
		}
		if err := t.q.Empty(ctx, held.Grn); err != nil {
			return pgxerr.Classify(err, "empty seat", nil, nil)
		}
		if err := t.move(ctx, db.MoveParams{SeatGrn: held.Grn, What: "removed", Version: held.AcceptedVersion, BotGrn: held.BotGrn}, by); err != nil {
			return err
		}
		return t.endRegistration(ctx, held.BotGrn)
	})
}
