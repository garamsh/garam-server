package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
)

// TurnsListening is the channel a write of a turn's stop or watch, and
// its deletion, are announced on, waking the requests held on it.
func TurnsListening(wakes *chat.TurnWakes) pglisten.Channel {
	return pglisten.Channel{
		// The name the triggers of migration 000225 announce on.
		Name:      "garam_chat_turn",
		Connected: wakes.WakeAll,
		Notified: func(_ context.Context, turn string) error {
			wakes.Wake(turn)
			return nil
		},
	}
}

// Keyless is the KeySpace of a process given no root key: a report's
// state and times are kept and its words are dropped (ADR-0418 decision
// 2).
func Keyless(pool *pgxpool.Pool) KeySpace { return keyless{pool} }

type keyless struct{ pool *pgxpool.Pool }

func (k keyless) WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error {
	t, err := k.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, "begin "+what, nil, nil)
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := fn(t, noKeys{}); err != nil {
		return err
	}
	return pgxerr.Classify(t.Commit(ctx), "commit "+what, nil, nil)
}

var errNoRootKey = errorx.New(errorx.KindUnavailable, "this process was given no root key")

type noKeys struct{}

func (noKeys) Write(context.Context, seal.Owner, string) (*seal.Page, error) {
	return nil, errNoRootKey
}

func (noKeys) Version(context.Context, seal.Owner, int32, string) (*seal.Page, error) {
	return nil, errNoRootKey
}
