package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/registration"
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return seat.Mail{}, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	bot, err := q.SeatForMail(ctx, db.SeatForMailParams{OrgGrn: org.String(), Grn: address.String()})
	if err != nil {
		return seat.Mail{}, pgxerr.Classify(err, "hold seat", seat.ErrNotFound, nil)
	}
	if bot != "" {
		return seat.Mail{}, seat.ErrOccupied
	}
	held, err := q.CountMail(ctx, address.String())
	if err != nil {
		return seat.Mail{}, pgxerr.Classify(err, "count what waits", nil, nil)
	}
	if held >= registration.MaxWaiting {
		return seat.Mail{}, registration.ErrMailboxFull
	}
	p := db.PutMailParams{SeatGrn: address.String(), Body: body}
	fromBot := writer.ServiceType == registration.ServiceType
	if fromBot {
		p.FromBotGrn = text(writer.String())
	} else {
		p.PersonGrn = text(writer.String())
	}
	put, err := q.PutMail(ctx, p)
	if err != nil {
		return seat.Mail{}, pgxerr.Classify(err, "store mail", nil, nil)
	}
	if fromBot {
		if err := auditpg.RecordSend(ctx, tx, audit.Authorized(writer, address, put.ID, put.CreatedAt.Time)); err != nil {
			return seat.Mail{}, err
		}
	}
	return seat.Mail{ID: put.ID, Seat: address, Body: body, CreatedAt: put.CreatedAt.Time.UTC()},
		pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}

// Left implements seat.MailStore.
func (s *Store) Left(ctx context.Context, org, writer grn.GRN, f listfilter.Filter) ([]seat.Mail, error) {
	after, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.MailOf(ctx, db.MailOfParams{
		OrgGrn: org.String(), Writer: writer.String(), After: after, AfterID: f.After.ID, Max: pgxtype.Rows(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what waits", nil, nil)
	}
	out := make([]seat.Mail, len(rows))
	for i, r := range rows {
		address, err := parse(r.SeatGrn)
		if err != nil {
			return nil, err
		}
		out[i] = seat.Mail{ID: r.ID, Seat: address, Body: r.Body, CreatedAt: r.CreatedAt.Time.UTC()}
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
