package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// Places are the instances of one organization, held in one
// transaction so that no declaration of them is written under it.
type Places struct {
	q    *db.Queries
	keys seal.Keys
	held []db.HoldOrgInstancesRow
}

// HoldPlaces holds every instance of orgGRN in tx, as a declaration
// write holds its one, for a change of what is handed out to them all.
// keys are the transaction's.
func HoldPlaces(ctx context.Context, tx pgx.Tx, keys seal.Keys, orgGRN grn.GRN) (Places, error) {
	q := db.New(tx)
	if err := q.LockOrgPages(ctx, orgGRN.String()); err != nil {
		return Places{}, pgxerr.Classify(err, "lock pages", nil, nil)
	}
	held, err := q.HoldOrgInstances(ctx, orgGRN.String())
	if err != nil {
		return Places{}, pgxerr.Classify(err, "hold instances", nil, nil)
	}
	return Places{q: q, keys: keys, held: held}, nil
}

// Rehand raises the generation of each live Bot declaration that is
// handed out differently under after than under before, and appends its
// apply, so that no connector keeps the older answer (ADR-0431 decision
// 4). One that does not open holds back none of the others: it is handed
// out to nobody, and under after once it is declared again.
func (p Places) Rehand(ctx context.Context, before, after bot.Reach) error {
	for _, place := range p.held {
		g, err := storedGRN(place.Grn)
		if err != nil {
			return err
		}
		if err := p.rehandAt(ctx, g, before, after, place.DecidedAt.Time.UTC()); err != nil {
			return err
		}
	}
	return nil
}

func (p Places) rehandAt(ctx context.Context, g grn.GRN, before, after bot.Reach, now time.Time) error {
	rows, err := p.q.ListLiveDeclarations(ctx, g.String())
	if err != nil {
		return pgxerr.Classify(err, "list declarations", nil, nil)
	}
	for _, row := range rows {
		held, err := object(ctx, p.keys, row)
		if errors.Is(err, sealedtext.ErrUnreadable) {
			continue
		}
		if err != nil {
			return err
		}
		changed, err := before.HandsOutDifferently(after, held)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		kept, err := keep(ctx, p.q, p.keys, g, row.ID, held)
		if err != nil {
			return err
		}
		if _, err := write(ctx, p.q, g, db.WriteDeclarationParams{
			ID: row.ID, InstanceGrn: g.String(), Generation: row.Generation + 1,
			Kind: row.Kind, Namespace: row.Namespace, Name: row.Name,
			Object: kept.Plain, ObjectSealed: kept.Sealed, KeyVersion: kept.Version, WrittenAt: pgxtype.Timestamptz(now), Traceparent: traceparentOf(ctx),
		}, bot.OpApply, now); err != nil {
			return err
		}
	}
	return nil
}
