package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// GivePage shares a page with a bot in the transaction that puts it in
// a seat, under the organization's lock, and says whether it did: the page
// takes the scope that decides it with the bot added. One that may not be
// shared, or that a listed page above keeps from the bot, is not (ADR-0393
// decision 5, ADR-0507 decision 11). Whether by may share it was asked
// before, and the approval is the confirmation. asker may be zero.
func GivePage(ctx context.Context, tx pgx.Tx, org, by, bot grn.GRN, id string, role document.ShareRole, asker document.Asker) (bool, error) {
	q := &queries{Queries: db.New(tx)}
	pid, err := nodeID(id)
	if err != nil {
		return false, nil
	}
	page, err := q.PageToGive(ctx, db.PageToGiveParams{OrgGrn: org.String(), ID: pid})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, pgxerr.Classify(err, "hold page", nil, nil)
	}
	memory, err := underMemory(ctx, q, org, pid)
	if err != nil {
		return false, err
	}
	if document.Shareable(document.NodeKind(page.Kind), page.Trashed, memory) != nil || page.Reserved {
		return false, nil
	}
	plan, err := planScope(ctx, q, org, by.String(), pid, asker,
		func(own document.Scope, above []document.Above) (document.Scope, []document.Above, error) {
			held := document.Deciding(own, above)
			if held.Kind == document.ScopeEveryone && held.With(bot.String(), role).Same(held) {
				return own, above, nil
			}
			return held.With(bot.String(), role), above, nil
		})
	if err != nil {
		return false, err
	}
	if plan.ownNow.Same(plan.own) {
		return true, nil
	}
	if len(plan.ownNow.Shares) > document.MaxShares {
		return false, nil
	}
	for _, refuses := range []func() error{plan.gate, func() error { return plan.ruled(ctx) }} {
		err := refuses()
		if errorx.IsKind(err, errorx.KindPermissionDenied) || errors.Is(err, document.ErrPageRule) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	if err := writeScope(ctx, q, org, by.String(), pid, plan.ownNow); err != nil {
		return false, err
	}
	return true, plan.settle(ctx, q)
}
