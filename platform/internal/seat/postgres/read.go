package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Get implements seat.Store.
func (s *Store) Get(ctx context.Context, org, address grn.GRN) (seat.Seat, error) {
	var out seat.Seat
	err := s.keys.WithSpaceKeys(ctx, "read a seat", func(tx pgx.Tx, keys seal.Keys) error {
		var err error
		out, err = get(ctx, s.q.WithTx(tx), keys, org, address.String())
		return err
	})
	return out, err
}

// get reads one seat with its instructions.
func get(ctx context.Context, q *db.Queries, keys seal.Keys, org grn.GRN, address string) (seat.Seat, error) {
	found, err := list(ctx, q, db.SeatsParams{OrgGrn: org.String(), Grn: text(address), Max: 1})
	if err != nil {
		return seat.Seat{}, err
	}
	if len(found) == 0 {
		return seat.Seat{}, seat.ErrNotFound
	}
	out := found[0]
	terms, err := q.Terms(ctx, db.TermsParams{SeatGrn: address, Version: int32(out.Last.Number)})
	if err != nil {
		return seat.Seat{}, pgxerr.Classify(err, "read terms", seat.ErrNotFound, nil)
	}
	if out.Last.Instructions, err = instructions(ctx, keys, org, terms); err != nil {
		return seat.Seat{}, err
	}
	out.Last.By, err = parse(terms.WrittenBy)
	return out, err
}

// instructions answers what one version of a seat's terms tells its bot.
// What does not open is an error, and never nothing to be told.
func instructions(ctx context.Context, keys seal.Keys, org grn.GRN, t db.BotSeatTerm) (string, error) {
	read, err := sealedtext.Read(ctx, keys, keptTerms(org, t))
	if err != nil {
		return "", err
	}
	return read[0], nil
}

// termsAt is where the instructions of a version of a seat's terms are
// kept that were written for it.
func termsAt(org grn.GRN, address string, version int32) sealedtext.Place {
	return registrationpg.InstructionsAt(org.String(), address+" "+strconv.Itoa(int(version)))
}

// keptTerms are the instructions of t and their place: the version's own,
// or the one they were copied from.
func keptTerms(org grn.GRN, t db.BotSeatTerm) sealedtext.Kept {
	at := termsAt(org, t.SeatGrn, t.Version)
	if t.SealedFor.Valid {
		at = registrationpg.InstructionsAt(org.String(), t.SealedFor.String)
	}
	return sealedtext.Kept{Place: at, Text: sealedtext.Text{Plain: t.Instructions, Sealed: t.InstructionsSealed, Version: t.KeyVersion}}
}

// SeatOf implements seat.Store.
func (s *Store) SeatOf(ctx context.Context, org grn.GRN, request string) (grn.GRN, error) {
	address, err := s.q.SeatOfRequest(ctx, db.SeatOfRequestParams{ID: request, OrgGrn: org.String()})
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "read the seat of a request", seat.ErrRequestNotFound, nil)
	}
	return parse(address)
}

// List implements seat.Store.
func (s *Store) List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]seat.Seat, error) {
	return list(ctx, s.q, db.SeatsParams{
		OrgGrn: org.String(), AfterName: f.After.Key, AfterGrn: f.After.ID, Max: pgxtype.Rows(f.Limit),
	})
}

func list(ctx context.Context, q *db.Queries, p db.SeatsParams) ([]seat.Seat, error) {
	rows, err := q.Seats(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, "read seats", nil, nil)
	}
	addresses := make([]string, len(rows))
	for i, r := range rows {
		addresses[i] = r.BotSeat.Grn
	}
	teams, err := teamsOf(ctx, q, addresses)
	if err != nil {
		return nil, err
	}
	out := make([]seat.Seat, len(rows))
	for i, r := range rows {
		if out[i], err = seatOf(r); err != nil {
			return nil, err
		}
		out[i].Teams, out[i].TeamsApart = teams[r.BotSeat.Grn].of, teams[r.BotSeat.Grn].apart
		if out[i].Bot == nil {
			out[i].TeamsApart = nil
		}
	}
	return out, nil
}

// teamSet is the teams a seat is in, and those of a filled one that it
// or its bot is in and the other is not.
type teamSet struct{ of, apart []seat.Named }

func teamsOf(ctx context.Context, q *db.Queries, addresses []string) (map[string]teamSet, error) {
	rows, err := q.TeamsOfSeats(ctx, addresses)
	if err != nil {
		return nil, pgxerr.Classify(err, "read teams of seats", nil, nil)
	}
	out := map[string]teamSet{}
	for _, r := range rows {
		team, err := named(r.Grn, r.Name)
		if err != nil {
			return nil, err
		}
		set := out[r.SeatGrn]
		if r.OfSeat {
			set.of = append(set.of, *team)
		}
		if r.OfSeat != r.OfBot {
			set.apart = append(set.apart, *team)
		}
		out[r.SeatGrn] = set
	}
	return out, nil
}

func seatOf(r db.SeatsRow) (seat.Seat, error) {
	s := r.BotSeat
	address, err := parse(s.Grn)
	if err != nil {
		return seat.Seat{}, err
	}
	org, err := parse(s.OrgGrn)
	if err != nil {
		return seat.Seat{}, err
	}
	out := seat.Seat{
		GRN: address, Organization: org, State: seat.State(s.State),
		Last:              seat.Version{Terms: seat.Terms{Name: r.Name, Job: r.Job}, Number: int(s.Version), At: r.WrittenAt.Time.UTC()},
		InstructionsShown: s.InstructionsShown, About: r.About.String, CreatedAt: s.CreatedAt.Time.UTC(),
	}
	if r.KeeperGrn.Valid {
		if out.Keeper, err = named(r.KeeperGrn.String, r.KeeperName.String); err != nil {
			return seat.Seat{}, err
		}
	}
	if s.BotGrn.Valid {
		if out.Bot, err = botOf(r); err != nil {
			return seat.Seat{}, err
		}
	}
	if r.RequestID.Valid {
		member, err := named(r.MemberGrn.String, r.MemberName.String)
		if err != nil {
			return seat.Seat{}, err
		}
		out.Request = &seat.Request{
			ID: r.RequestID.String, By: seat.Side(r.Began.String), Member: *member,
			Version: int(r.RequestVersion.Int32), At: r.MadeAt.Time.UTC(),
		}
	}
	return out, nil
}

func botOf(r db.SeatsRow) (*seat.Bot, error) {
	bot, err := parse(r.BotSeat.BotGrn.String)
	if err != nil {
		return nil, err
	}
	owner, err := named(r.OwnerGrn.String, r.OwnerName.String)
	if err != nil {
		return nil, err
	}
	out := &seat.Bot{
		GRN: bot, Name: r.BotName.String, Owner: *owner, Isolation: registration.Isolation(r.Isolation.String),
		Accepted: int(r.BotSeat.AcceptedVersion.Int32), Declined: int(r.BotSeat.DeclinedVersion.Int32), Since: r.BotSeat.FilledAt.Time.UTC(),
	}
	if r.Engine.Valid {
		out.AI = &registration.ToldAI{
			AI: registration.AI{Engine: r.Engine.String, Company: r.Company.String, Model: r.Model.String}, At: r.AiToldAt.Time.UTC(),
		}
	}
	return out, nil
}

// Mine implements seat.Store.
func (s *Store) Mine(ctx context.Context, member grn.GRN, f listfilter.Filter) ([]seat.Mine, error) {
	before, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	var out []seat.Mine
	err = s.keys.WithSpaceKeys(ctx, "read a member's seats", func(tx pgx.Tx, keys seal.Keys) error {
		out, err = mine(ctx, s.q.WithTx(tx), keys, db.MineParams{
			MemberGrn: member.String(), Before: before, BeforeID: f.After.ID, Max: pgxtype.Rows(f.Limit),
		})
		return err
	})
	return out, err
}

// mineOf reads the one of a member's seats whose live request, or whose
// bot, id names. Instructions that do not open are an error.
func mineOf(ctx context.Context, q *db.Queries, keys seal.Keys, member grn.GRN, id string) (seat.Mine, error) {
	found, err := mine(ctx, q, keys, db.MineParams{MemberGrn: member.String(), ID: text(id), Max: 1})
	if err != nil {
		return seat.Mine{}, err
	}
	if len(found) == 0 {
		return seat.Mine{}, seat.ErrNotFound
	}
	if found[0].Last.Unreadable || found[0].Accepted != nil && found[0].Accepted.Unreadable {
		return seat.Mine{}, errorx.Wrap(sealedtext.ErrUnreadable, "the instructions of "+found[0].Seat.String())
	}
	return found[0], nil
}

func mine(ctx context.Context, q *db.Queries, keys seal.Keys, p db.MineParams) ([]seat.Mine, error) {
	rows, err := q.Mine(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, "read a member's seats", nil, nil)
	}
	addresses := make([]string, 0, len(rows))
	for _, r := range rows {
		addresses = append(addresses, r.SeatGrn)
	}
	teams, err := teamsOf(ctx, q, addresses)
	if err != nil {
		return nil, err
	}
	told, err := openMine(ctx, keys, rows)
	if err != nil {
		return nil, err
	}
	out := make([]seat.Mine, len(rows))
	for i, r := range rows {
		if out[i], err = mineRow(p.MemberGrn, r, told[i]); err != nil {
			return nil, err
		}
		if out[i].State != seat.MyRemoved {
			out[i].Teams = teams[r.SeatGrn].of
		}
	}
	return out, nil
}

// mineTold is what a seat of a member's and the registration of the bot
// in it say.
type mineTold struct{ terms, soul sealedtext.Opened }

// openMine opens what each row tells. What does not open in one
// organization, or its key, keeps back nothing of another's.
func openMine(ctx context.Context, keys seal.Keys, rows []db.MineRow) ([]mineTold, error) {
	kept := make([]sealedtext.Kept, 0, 2*len(rows))
	for _, r := range rows {
		org, err := parse(r.OrgGrn)
		if err != nil {
			return nil, err
		}
		kept = append(kept, keptTerms(org, db.BotSeatTerm{
			SeatGrn: r.SeatGrn, Version: r.Version.Int32, Instructions: r.Instructions.String,
			InstructionsSealed: r.InstructionsSealed, SealedFor: r.SealedFor, KeyVersion: r.KeyVersion.Int32,
		}), sealedtext.Kept{
			Place: registrationpg.InstructionsAt(r.OrgGrn, r.BotGrn.String),
			Text:  sealedtext.Text{Plain: r.Soul.String, Sealed: r.SoulSealed, Version: r.SoulKeyVersion.Int32},
		})
	}
	opened, err := sealedtext.OpenApart(ctx, keys, kept...)
	if err != nil {
		return nil, err
	}
	out := make([]mineTold, len(rows))
	for i := range rows {
		out[i] = mineTold{terms: opened[2*i], soul: opened[2*i+1]}
	}
	return out, nil
}

func mineRow(member string, r db.MineRow, told mineTold) (seat.Mine, error) {
	org, err := named(r.OrgGrn, r.OrgName)
	if err != nil {
		return seat.Mine{}, err
	}
	address, err := parse(r.SeatGrn)
	if err != nil {
		return seat.Mine{}, err
	}
	out := seat.Mine{Organization: *org, Seat: address, State: seat.MyState(r.State)}
	if r.BotGrn.Valid {
		if out.Bot, err = parse(r.BotGrn.String); err != nil {
			return seat.Mine{}, err
		}
	}
	if out.State == seat.MyRemoved {
		// Of a seat that is another's by now, or gone, nothing but the
		// member's own registration is answered.
		out.Last, out.Since, out.RemovedAt = acceptedOf(r, told.soul), r.DecidedAt.Time.UTC(), r.At.Time.UTC()
		return out, nil
	}
	out.Last = seat.Version{
		Terms:  seat.Terms{Name: r.Name.String, Job: r.Job.String, Instructions: told.terms.Text},
		Number: int(r.Version.Int32), At: r.WrittenAt.Time.UTC(), Unreadable: told.terms.Unreadable,
	}
	if r.KeeperGrn.Valid {
		if out.Keeper, err = named(r.KeeperGrn.String, r.KeeperName.String); err != nil {
			return seat.Mine{}, err
		}
	}
	if out.State == seat.MyFilled {
		out.Declined, out.Since = int(r.DeclinedVersion.Int32), r.FilledAt.Time.UTC()
		if r.PcID.Valid {
			out.PC = &seat.PC{ID: r.PcID.String, Name: r.PcName.String}
		}
		if accepted := acceptedOf(r, told.soul); accepted.Number != out.Last.Number {
			out.Accepted = &accepted
		}
		return out, nil
	}
	who, err := named(member, r.MemberName.String)
	if err != nil {
		return seat.Mine{}, err
	}
	out.Request = &seat.Request{ID: r.ID, By: seat.ByOrganization, Member: *who, Version: int(r.RequestVersion.Int32), At: r.At.Time.UTC()}
	if out.State == seat.MyApplied {
		out.Request.By = seat.ByMember
		// An application opens no instructions (garam ADR-0394).
		if !r.InstructionsShown.Bool && r.WrittenBy.String != member {
			out.Last.Instructions, out.Last.Hidden, out.Last.Unreadable = "", true, false
		}
	}
	return out, nil
}

// acceptedOf is the version a bot runs, or ran, with, as its
// registration has it.
func acceptedOf(r db.MineRow, soul sealedtext.Opened) seat.Version {
	at := r.AcceptedAt
	if !at.Valid {
		at = r.DecidedAt
	}
	return seat.Version{
		Terms:  seat.Terms{Name: r.BotName.String, Job: r.BotJob.String, Instructions: soul.Text},
		Number: int(r.SoulVersion.Int32), At: at.Time.UTC(), Unreadable: soul.Unreadable,
	}
}

func named(address, name string) (*seat.Named, error) {
	g, err := parse(address)
	if err != nil {
		return nil, err
	}
	return &seat.Named{GRN: g, Name: name}, nil
}

func parse(address string) (grn.GRN, error) {
	g, err := grn.Parse(address)
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "parse stored GRN", errorx.KindInternal)
	}
	return g, nil
}
