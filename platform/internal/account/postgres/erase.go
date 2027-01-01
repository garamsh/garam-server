package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/account/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Due implements account.Eraser.
func (s *Store) Due(ctx context.Context) ([]grn.GRN, error) {
	const op = "list the accounts to erase"
	rows, err := db.New(s.pool).Due(ctx)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	due := make([]grn.GRN, len(rows))
	for i, row := range rows {
		if due[i], err = grn.Parse(row); err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
	}
	return due, nil
}

// Overdue implements account.Eraser.
func (s *Store) Overdue(ctx context.Context, past time.Duration) (int, error) {
	n, err := db.New(s.pool).CountOverdue(ctx, past.Seconds())
	if err != nil {
		return 0, pgxerr.Classify(err, "count the accounts past their date", nil, nil)
	}
	return int(n), nil
}

// Erase implements account.Eraser. Each step is a transaction of its own
// or several, and does nothing where it was done before, so what a process
// left is taken up from the first.
func (s *Store) Erase(ctx context.Context, who grn.GRN) error {
	const op = "erase account"
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	defer conn.Release()
	q, g := db.New(conn), who.String()
	mine, err := q.TryErasing(ctx, g)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if !mine {
		return nil
	}
	defer func() {
		// The lock lasts as long as the connection, so one it is not given
		// back on is closed.
		if err := q.LeaveErasing(context.WithoutCancel(ctx), g); err != nil {
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()

	if s.services == nil {
		return errorx.New(errorx.KindInternal, "erasing has no services to ask")
	}
	due, err := s.begin(ctx, who)
	if err != nil || !due {
		return err
	}
	if err := s.chats.EraseOf(ctx, who); err != nil {
		return err
	}
	orgs, err := q.OrgsOf(ctx, g)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for _, o := range orgs {
		in, err := grn.Parse(o)
		if err != nil {
			return errorx.Wrap(err, op, errorx.KindInternal)
		}
		// An organization deleted meanwhile has no member to remove.
		if err := s.orgs.RemoveMember(ctx, in, who, ""); err != nil && !errors.Is(err, org.ErrMemberNotFound) {
			return err
		}
	}
	subject, date, err := s.subject(ctx, who)
	if err != nil {
		return err
	}
	// Past the wait the base runs what each service declared, so a service
	// that hangs is not asked again first.
	if time.Since(date) < orgservice.DeclaredAfter {
		done, err := s.services.Ask(ctx, subject)
		if err != nil {
			return err
		}
		if !done {
			return account.ErrServicesBusy
		}
	}
	return s.finish(ctx, subject, date)
}

// subject is who as the services are asked about them, and the date they
// are erased on.
func (s *Store) subject(ctx context.Context, who grn.GRN) (orgservice.Subject, time.Time, error) {
	const op = "read who is erased"
	sub := orgservice.Subject{GRN: who}
	q := db.New(s.pool)
	due, err := q.ErasedAt(ctx, who.String())
	if err != nil {
		return sub, time.Time{}, pgxerr.Classify(err, op, nil, nil)
	}
	bots, err := q.BotsOf(ctx, who.String())
	if err != nil {
		return sub, time.Time{}, pgxerr.Classify(err, op, nil, nil)
	}
	for _, b := range bots {
		bot, err := grn.Parse(b)
		if err != nil {
			return sub, time.Time{}, errorx.Wrap(err, op, errorx.KindInternal)
		}
		sub.Bots = append(sub.Bots, bot)
	}
	return sub, due.Time, nil
}

// begin records that erasing who's account begins, after which nobody
// takes it back, or answers false where there is nothing to erase: it was
// taken back, or erased by another process. It answers a
// *account.LastOwnerError, and begins nothing, where who is the one owner
// of an organization.
func (s *Store) begin(ctx context.Context, who grn.GRN) (bool, error) {
	due := false
	err := s.hold(ctx, "begin erasing", who, func(tx pgx.Tx, held user.Deletion) error {
		due = held.Due(time.Now())
		if !due {
			return nil
		}
		q := db.New(tx)
		owned, err := ownedAlone(ctx, q, who)
		if err != nil {
			return err
		}
		if len(owned) > 0 {
			return &account.LastOwnerError{Organizations: owned}
		}
		if held.Started() {
			return nil
		}
		return q.BeginErasing(ctx, who.String())
	})
	if errors.Is(err, user.ErrUserNotFound) {
		return false, nil
	}
	return due, err
}

// finish erases what is left of the account, its row last, and leaves one
// record that it was deleted.
func (s *Store) finish(ctx context.Context, subject orgservice.Subject, date time.Time) error {
	const op = "finish erasing"
	who := subject.GRN
	g := who.String()
	erase := func(tx pgx.Tx, keys seal.Keys) error {
		q := db.New(tx)
		if err := q.BoundLockWait(ctx, lockWait); err != nil {
			return err
		}
		orgs, err := q.OrgsToClear(ctx, g)
		if err != nil {
			return err
		}
		if err := q.LockOrgPages(ctx, orgs); err != nil {
			return err
		}
		if _, err := q.LockUser(ctx, g); err != nil {
			return err
		}
		if err := s.services.Finish(ctx, tx, subject, date); err != nil {
			return err
		}
		// What a request ended is ended again: one already on its way then
		// may have written after it, and an older backup holds what was
		// there before. The connections' providers were asked then.
		if _, err := takeConnections(ctx, tx, who); err != nil {
			return err
		}
		if err := productpg.LeaveOrders(ctx, tx, keys, who); err != nil {
			return err
		}
		if err := each(ctx, g, q.EndConnectionFlowsOf, q.EndHeldSignInsOf, q.EndChatSignOutsOf, q.EndPresenceOf, q.EraseSeatMail, q.EraseSkillAcceptances, q.EraseChatMarksOf, q.EraseInboxRows,
			q.EraseChatSettingsOf, q.EraseKeptSecrets, q.EraseBotRunners, q.ErasePresenceStates, q.ErasePresence, q.EraseIntro,
			q.EraseStagedFiles, q.UnnameTaskErrandBots,
			q.UnnameChangedBots, q.EraseChangeSessions, q.EraseAccountEvents, q.EraseUser); err != nil {
			return err
		}
		return q.RecordDeletion(ctx, db.RecordDeletionParams{SubjectGrn: g, Change: "deleted"})
	}
	err := outlastRenewal(ctx, func() error { return s.keys.WithSpaceKeys(ctx, op, erase) })
	if errorx.KindOf(err) != errorx.KindUnknown {
		return err
	}
	return pgxerr.Classify(err, op, nil, nil)
}
