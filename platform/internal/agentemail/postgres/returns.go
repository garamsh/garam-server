package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ agentemail.Standing = (*Sends)(nil)

// TakeReturn implements agentemail.Standing.
func (s *Sends) TakeReturn(ctx context.Context, r agentemail.Return) (bool, error) {
	keys := make([]pgtype.UUID, 0, len(r.Keys))
	for _, key := range r.Keys {
		keys = append(keys, id(key))
	}
	of, err := db.New(s.pool).SendOfReturn(ctx, db.SendOfReturnParams{Keys: keys, ServiceID: r.ServiceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, pgxerr.Classify(err, "find the send of a return", nil, nil)
	}
	org, err := grn.Parse(of.OrgGrn)
	if err != nil {
		return false, err
	}
	var taken bool
	err = s.inOrg(ctx, org, "take a return", func(box mailbox) error {
		row, err := box.q.SendByKey(ctx, db.SendByKeyParams{OrgGrn: of.OrgGrn, Key: of.Key})
		if err != nil {
			return err
		}
		if agentemail.SendState(row.State) == agentemail.SendSending {
			return agentemail.ErrStillSending
		}
		if box.bot, err = grn.Parse(row.BotGrn); err != nil {
			return err
		}
		taken, err = s.takeReturn(ctx, box, row, r)
		return err
	})
	return taken, err
}

func (s *Sends) takeReturn(ctx context.Context, box mailbox, row db.EmailSend, r agentemail.Return) (bool, error) {
	digestKey, err := box.digestKey(ctx)
	if err != nil {
		return false, err
	}
	now := s.now()
	kind := string(r.Kind)
	if r.Suppressed {
		kind = "suppressed"
	}
	var marked int64
	for _, address := range r.Addresses {
		digest := partyDigest(digestKey, agentemail.Normal(address))
		// An address the send did not go to is not the service's to name.
		n, err := box.q.MarkReturned(ctx, db.MarkReturnedParams{
			OrgGrn: box.org.String(), SendKey: row.Key, AddressDigest: digest, Kind: kind,
			Report: pgtype.Text{String: r.Report, Valid: r.Report != ""},
		})
		if err != nil {
			return false, err
		}
		if n == 0 {
			continue
		}
		marked += n
		if err := box.q.KeepReturn(ctx, db.KeepReturnParams{
			OrgGrn: box.org.String(), AddressDigest: digest, Kind: string(r.Kind), At: at(now), Estimated: r.Estimated,
		}); err != nil {
			return false, err
		}
	}
	if marked == 0 {
		return false, nil
	}
	// One whose outcome was unknown is settled by it, and its request
	// goes.
	if err := box.q.ReturnSend(ctx, db.ReturnSendParams{OrgGrn: box.org.String(), Key: row.Key, StateAt: at(now)}); err != nil {
		return false, err
	}
	if err := box.q.DeleteSendRows(ctx, db.DeleteSendRowsParams{OrgGrn: box.org.String(), OfID: row.Key}); err != nil {
		return false, err
	}
	if r.Kind == agentemail.ReturnComplaint {
		if err := box.tellAdministrators(ctx, row); err != nil {
			return false, err
		}
	}
	counted, err := box.q.CountReturned(ctx, db.CountReturnedParams{
		OrgGrn: box.org.String(), ReturnsOver: agentemail.ReturnsOver, ReportsOver: agentemail.ReportsOver,
	})
	if err != nil {
		return false, err
	}
	if counted.Returns < int64(s.stopAt.Returns) && counted.Reports < int64(s.stopAt.Reports) {
		return true, nil
	}
	stopped, err := box.stop(ctx, at(now))
	if err != nil || !stopped {
		return true, err
	}
	return true, box.tellStopped(ctx)
}

// tellStopped puts a row that says sending stopped in each
// administrator's Inbox, which is not the row of any send.
func (m mailbox) tellStopped(ctx context.Context) error {
	administrators, err := m.q.Administrators(ctx, m.org.String())
	if err != nil {
		return err
	}
	of := uuid.New()
	// A list is paged by the ID a link ends in, which the organization's
	// own GRN has none of.
	link := grn.NewIn(m.org.Identifier, "iam", "email-stop", of.String()).String()
	for _, one := range administrators {
		if err := m.q.InsertStopRow(ctx, db.InsertStopRowParams{
			OwnerGrn: one, OrgGrn: m.org.String(), Link: link, OfID: id(of),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (m mailbox) tellAdministrators(ctx context.Context, row db.EmailSend) error {
	administrators, err := m.q.Administrators(ctx, m.org.String())
	if err != nil {
		return err
	}
	for _, one := range administrators {
		if err := m.row(ctx, one, "event", row.Key.Bytes, row.ThreadID.Bytes); err != nil {
			return err
		}
	}
	return nil
}

// stop stops the organization's sending, and says whether it was not
// stopped already.
func (m mailbox) stop(ctx context.Context, now pgtype.Timestamptz) (bool, error) {
	n, err := m.q.StopSending(ctx, db.StopSendingParams{OrgGrn: m.org.String(), At: now})
	if err != nil || n == 0 {
		return false, err
	}
	return true, m.q.RecordSendingChange(ctx, db.RecordSendingChangeParams{
		OrgGrn: m.org.String(), Event: "email.stopped",
	})
}

// Stop implements agentemail.Standing.
func (s *Sends) Stop(ctx context.Context, org grn.GRN) error {
	return s.byOperator(ctx, org, "stop an organization's sending", func(box mailbox) error {
		_, err := box.stop(ctx, at(s.now()))
		return err
	})
}

// Resume implements agentemail.Standing.
func (s *Sends) Resume(ctx context.Context, org grn.GRN) error {
	return s.byOperator(ctx, org, "resume an organization's sending", func(box mailbox) error {
		n, err := box.q.ResumeSending(ctx, db.ResumeSendingParams{OrgGrn: org.String(), At: at(s.now())})
		if err != nil || n == 0 {
			return err
		}
		return box.q.RecordSendingChange(ctx, db.RecordSendingChangeParams{
			OrgGrn: org.String(), Event: "email.resumed",
		})
	})
}

// byOperator runs fn for an organization there is, after every send that
// is being asked for. It reads no sealed text, so it needs no key.
func (s *Sends) byOperator(ctx context.Context, org grn.GRN, op string, fn func(mailbox) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		box := mailbox{q: db.New(tx), tx: tx, org: org}
		if err := known(ctx, box.q, org); err != nil {
			return err
		}
		if err := box.q.HoldSending(ctx); err != nil {
			return err
		}
		return fn(box)
	})
	if err != nil && errorx.KindOf(err) == errorx.KindUnknown {
		return pgxerr.Classify(err, op, nil, nil)
	}
	return err
}

// known refuses an organization there is none of, so that a slug typed
// wrong is not answered as done.
func known(ctx context.Context, q *db.Queries, org grn.GRN) error {
	there, err := q.OrgExists(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "find the organization", nil, nil)
	}
	if !there {
		return errorx.New(errorx.KindNotFound, "no such organization")
	}
	return nil
}

// Status implements agentemail.Standing.
func (s *Sends) Status(ctx context.Context, org grn.GRN) (agentemail.Sending, error) {
	q := db.New(s.pool)
	var out agentemail.Sending
	if err := known(ctx, q, org); err != nil {
		return out, err
	}
	state, err := q.SendingState(ctx, org.String())
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, pgxerr.Classify(err, "read an organization's sending", nil, nil)
	}
	out.Stopped, out.StoppedAt, out.ResumedAt = state.StoppedAt.Valid, state.StoppedAt.Time, state.ResumedAt.Time
	counted, err := q.CountReturned(ctx, db.CountReturnedParams{
		OrgGrn: org.String(), ReturnsOver: agentemail.ReturnsOver, ReportsOver: agentemail.ReportsOver,
	})
	if err != nil {
		return out, pgxerr.Classify(err, "count what came back", nil, nil)
	}
	out.Returns, out.Reports = int(counted.Returns), int(counted.Reports)
	return out, nil
}

// RemoveReturn implements agentemail.Standing.
func (s *Sends) RemoveReturn(ctx context.Context, org grn.GRN, address string) error {
	return s.inOrg(ctx, org, "take a return off", func(box mailbox) error {
		digestKey, err := box.digestKey(ctx)
		if err != nil {
			return err
		}
		digest := partyDigest(digestKey, agentemail.Normal(address))
		of, err := box.q.ReturnKindOf(ctx, db.ReturnKindOfParams{OrgGrn: org.String(), AddressDigest: digest})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		case agentemail.ReturnKind(of.Kind) == agentemail.ReturnComplaint && !of.Estimated:
			return agentemail.ErrRecipientReported
		}
		return box.q.DeleteBounce(ctx, db.DeleteBounceParams{OrgGrn: org.String(), AddressDigest: digest})
	})
}

// inOrg runs fn under the locks a send holds.
func (s *Sends) inOrg(ctx context.Context, org grn.GRN, op string, fn func(mailbox) error) error {
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		box := mailbox{q: db.New(tx), tx: tx, keys: keys, org: org}
		if err := box.q.HoldSending(ctx); err != nil {
			return err
		}
		if err := box.q.HoldMailboxes(ctx, org.String()); err != nil {
			return err
		}
		return fn(box)
	})
	if err != nil && !errors.Is(err, agentemail.ErrStillSending) && errorx.KindOf(err) == errorx.KindUnknown {
		return pgxerr.Classify(err, op, nil, nil)
	}
	return err
}
