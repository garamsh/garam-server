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
// a seat, under the organization's lock, and says whether it did: one
// that may not be shared, or that a page above keeps from the bot, is
// not (ADR-0393 decision 5). Whether by may share it was asked before.
func GivePage(ctx context.Context, tx pgx.Tx, org, by, bot grn.GRN, id string, role document.ShareRole) (bool, error) {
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
	if document.Shareable(document.NodeKind(page.Kind), page.Trashed, memory) != nil || page.Shares >= document.MaxShares {
		return false, nil
	}
	if err := withinListedAncestors(ctx, q, org, pid, []string{bot.String()}); err != nil {
		if errorx.IsKind(err, errorx.KindInvalidArgument) || errorx.IsKind(err, errorx.KindFailedPrecondition) {
			return false, nil
		}
		return false, err
	}
	err = q.PutNodeShare(ctx, db.PutNodeShareParams{NodeID: pid, RecipientGrn: bot.String(), Role: string(role), SharedBy: by.String()})
	return err == nil, pgxerr.Classify(err, "share page", nil, nil)
}
