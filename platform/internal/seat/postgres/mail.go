package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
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

var _ seat.MailStore = (*Store)(nil)

// Leave implements seat.MailStore. It holds the seat and not the
// organization, whose lock mail does not wait for.
func (s *Store) Leave(ctx context.Context, org, address, writer grn.GRN, body string) (seat.Mail, error) {
	if err := registration.ValidateBody(body); err != nil {
		return seat.Mail{}, err
	}
	var left seat.Mail
	err := s.keys.WithSpaceKeys(ctx, "leave mail at a seat", func(tx pgx.Tx, keys seal.Keys) error {
		q := s.q.WithTx(tx)
		bot, err := q.SeatForMail(ctx, db.SeatForMailParams{OrgGrn: org.String(), Grn: address.String()})
		if err != nil {
			return pgxerr.Classify(err, "hold seat", seat.ErrNotFound, nil)
		}
		if bot != "" {
			return seat.ErrOccupied
		}
		held, err := q.CountMail(ctx, address.String())
		if err != nil {
			return pgxerr.Classify(err, "count what waits", nil, nil)
		}
		if held >= registration.MaxWaiting {
			return registration.ErrMailboxFull
		}
		id, text, err := registrationpg.SealMail(ctx, keys, address, body)
		if err != nil {
			return err
		}
		p := db.PutMailParams{ID: id, SeatGrn: address.String(), Body: text.Plain, BodySealed: text.Sealed, KeyVersion: text.Version}
		by := pgtype.Text{String: writer.String(), Valid: true}
		fromBot := writer.ServiceType == registration.ServiceType
		if fromBot {
			p.FromBotGrn = by
		} else {
			p.PersonGrn = by
		}
		at, err := q.PutMail(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, "store mail", nil, nil)
		}
		left = seat.Mail{ID: id, Seat: address, Body: body, CreatedAt: at.Time.UTC()}
		if !fromBot {
			return nil
		}
		return auditpg.RecordSend(ctx, tx, audit.Authorized(writer, address, id, at.Time))
	})
	if err != nil {
		return seat.Mail{}, err
	}
	return left, nil
}

// tell stores a message from the address of a seat, one that is deleted
// too, to a member.
func tell(ctx context.Context, q *db.Queries, keys seal.Keys, address grn.GRN, who, body string) error {
	id, text, err := registrationpg.SealMail(ctx, keys, address, body)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.TellMember(ctx, db.TellMemberParams{
		ID: id, SeatGrn: address.String(), Who: pgtype.Text{String: who, Valid: true},
		Body: text.Plain, BodySealed: text.Sealed, KeyVersion: text.Version,
	}), "tell a member", nil, nil)
}

// keptMail is the text of the piece id that waits at a seat, in its place.
func keptMail(address grn.GRN, id string, text sealedtext.Text) (sealedtext.Kept, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return sealedtext.Kept{}, errorx.Wrap(err, "stored mail", errorx.KindInternal)
	}
	return sealedtext.Kept{Place: registrationpg.MailAt(address, u), Text: text}, nil
}

// Left implements seat.MailStore.
func (s *Store) Left(ctx context.Context, org, writer grn.GRN, f listfilter.Filter) ([]seat.Mail, error) {
	after, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	var out []seat.Mail
	err = s.keys.WithSpaceKeys(ctx, "read what waits", func(tx pgx.Tx, keys seal.Keys) error {
		rows, err := s.q.WithTx(tx).MailOf(ctx, db.MailOfParams{
			OrgGrn: org.String(), Writer: writer.String(), After: after, AfterID: f.After.ID, Max: pgxtype.Rows(f.Limit),
		})
		if err != nil {
			return pgxerr.Classify(err, "read what waits", nil, nil)
		}
		out = make([]seat.Mail, len(rows))
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			address, err := parse(r.SeatGrn)
			if err != nil {
				return err
			}
			out[i] = seat.Mail{ID: r.ID, Seat: address, CreatedAt: r.CreatedAt.Time.UTC()}
			if kept[i], err = keptMail(address, r.ID, sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion}); err != nil {
				return err
			}
		}
		said, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Body = said[i].Text
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// TakeMailBack implements seat.MailStore.
func (s *Store) TakeMailBack(ctx context.Context, org, address, writer grn.GRN, id string) error {
	if address.Organization != org.Identifier {
		return seat.ErrMailNotFound
	}
	n, err := s.q.TakeMail(ctx, db.TakeMailParams{ID: id, SeatGrn: address.String(), Writer: writer.String()})
	if err != nil {
		return pgxerr.Classify(err, "take mail back", nil, nil)
	}
	if n > 0 {
		return nil
	}
	given, err := s.q.MailGiven(ctx, db.MailGivenParams{ID: id, SeatGrn: address.String(), Writer: writer.String()})
	if err != nil {
		return pgxerr.Classify(err, "read who was given the mail", nil, nil)
	}
	if given {
		return seat.ErrMailGiven
	}
	return seat.ErrMailNotFound
}

// Kept implements seat.Store.
func (s *Store) Kept(ctx context.Context, org grn.GRN, seats []grn.GRN) (map[grn.GRN]seat.Kept, error) {
	addresses := make([]string, len(seats))
	for i, g := range seats {
		addresses[i] = g.String()
	}
	leftOut, err := rights(ctx, s.q, db.RightsParams{OrgGrn: org.String(), LeftOutOf: addresses})
	if err != nil {
		return nil, err
	}
	waiting, err := s.q.Waiting(ctx, addresses)
	if err != nil {
		return nil, pgxerr.Classify(err, "count what waits", nil, nil)
	}
	writers, err := s.q.Writers(ctx, db.WritersParams{Seats: addresses, Max: seat.MaxWriters})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who wrote what waits", nil, nil)
	}
	bots, err := s.botsOf(ctx, addresses...)
	if err != nil {
		return nil, err
	}
	out := make(map[grn.GRN]seat.Kept, len(seats))
	for _, w := range waiting {
		address, err := parse(w.SeatGrn)
		if err != nil {
			return nil, err
		}
		kept := seat.Kept{LeftOut: leftOut[w.SeatGrn], Waiting: seat.Waiting{Messages: int(w.Messages)}, Bots: bots[w.SeatGrn]}
		if w.Since.Valid {
			kept.Waiting.Since = w.Since.Time.UTC()
		}
		for _, by := range writers {
			if by.SeatGrn != w.SeatGrn {
				continue
			}
			who, err := named(by.Who, by.Name)
			if err != nil {
				return nil, err
			}
			kept.Waiting.From = append(kept.Waiting.From, *who)
		}
		out[address] = kept
	}
	return out, nil
}

// LeftAt implements seat.Store.
func (s *Store) LeftAt(ctx context.Context, address, writer grn.GRN, f listfilter.Filter) ([]seat.Mail, error) {
	const op = "read what waits at a seat"
	before, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	var out []seat.Mail
	err = s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		rows, err := s.q.WithTx(tx).LeftAt(ctx, db.LeftAtParams{
			SeatGrn: address.String(), Writer: writer.String(), Before: before, BeforeID: f.After.ID, Max: pgxtype.Rows(f.Limit),
		})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out = make([]seat.Mail, len(rows))
		kept := make([]sealedtext.Kept, len(rows))
		for i, r := range rows {
			out[i] = seat.Mail{ID: r.ID, Seat: address, CreatedAt: r.CreatedAt.Time.UTC()}
			if kept[i], err = keptMail(address, r.ID, sealedtext.Text{Plain: r.Body, Sealed: r.BodySealed, Version: r.KeyVersion}); err != nil {
				return err
			}
		}
		said, err := sealedtext.Open(ctx, keys, kept...)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Body = said[i].Text
		}
		return nil
	})
	return out, err
}

// LatestLeft implements seat.Store.
func (s *Store) LatestLeft(ctx context.Context, org, writer grn.GRN) (map[string]time.Time, error) {
	rows, err := s.q.LatestLeft(ctx, db.LatestLeftParams{Writer: writer.String(), Prefix: "grn:" + org.Identifier + "/"})
	if err != nil {
		return nil, pgxerr.Classify(err, "read when somebody last left mail", nil, nil)
	}
	out := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		out[r.SeatGrn] = r.At.Time.UTC()
	}
	return out, nil
}
