package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Create persists a new Bot and its execution row, in one
// transaction, so no bot exists without the row the execution fence
// locks (ADR-0080).
func (s *ExecutionStore) Create(ctx context.Context, a *bot.Bot) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.q.WithTx(tx)
	if err := q.CreateBot(ctx, db.CreateBotParams{
		Grn:               a.GRN.String(),
		OrgGrn:            a.Organization.String(),
		ProvisioningState: string(a.ProvisioningState),
		RuntimeState:      string(a.RuntimeState),
		CreatedAt:         pgxtype.Timestamptz(a.CreatedAt),
		UpdatedAt:         pgxtype.Timestamptz(a.UpdatedAt),
	}); err != nil {
		return pgxerr.Classify(err, "create", nil, bot.ErrBotAlreadyExists)
	}
	if err := q.CreateBotExecution(ctx, db.CreateBotExecutionParams{
		BotGrn:    a.GRN.String(),
		UpdatedAt: pgxtype.Timestamptz(a.CreatedAt),
	}); err != nil {
		return pgxerr.Classify(err, "create", nil, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit")
	}
	return nil
}

// Get returns the Bot with the given GRN, or ErrBotNotFound.
func (s *ExecutionStore) Get(ctx context.Context, g grn.GRN) (*bot.Bot, error) {
	row, err := s.q.GetBot(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get", bot.ErrBotNotFound, nil)
	}
	return rowToBot(row)
}

// ListByOrg returns the organization's bots ordered by GRN.
func (s *ExecutionStore) ListByOrg(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*bot.Bot, error) {
	rows, err := s.q.ListBotsByOrg(ctx, db.ListBotsByOrgParams{
		OrgGrn:   orgGRN.String(),
		AfterGrn: f.After.ID,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list bots", nil, nil)
	}
	bots := make([]*bot.Bot, 0, len(rows))
	for _, row := range rows {
		a, err := rowToBot(row)
		if err != nil {
			return nil, err
		}
		bots = append(bots, a)
	}
	return bots, nil
}

// ListOwn implements bot.Store.
func (s *ExecutionStore) ListOwn(ctx context.Context, orgGRN grn.GRN, only string, f listfilter.Filter) ([]bot.Own, error) {
	rows, err := s.q.ListOwnBots(ctx, db.ListOwnBotsParams{
		OrgGrn: orgGRN.String(), AfterGrn: f.After.ID, Only: pgtype.Text{String: only, Valid: only != ""}, RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the bots of an organization's own", nil, nil)
	}
	out := make([]bot.Own, len(rows))
	for i, row := range rows {
		g, err := grn.Parse(row.Grn)
		if err != nil {
			return nil, errorx.Wrap(err, "parse the GRN of a bot", errorx.KindInternal)
		}
		out[i] = bot.Own{GRN: g, ProvisioningState: bot.ProvisioningState(row.ProvisioningState), RuntimeState: bot.RuntimeState(row.RuntimeState)}
	}
	return out, nil
}

// ReportProvisioningState records what the operator assigned at epoch
// reports about the bot's pod.
func (s *ExecutionStore) ReportProvisioningState(ctx context.Context, botGRN grn.GRN, epoch int, state bot.ProvisioningState) (*bot.Bot, error) {
	e, err := narrowEpoch(epoch)
	if err != nil {
		return nil, err
	}
	row, err := s.q.ReportBotProvisioningState(ctx, db.ReportBotProvisioningStateParams{
		Grn:               botGRN.String(),
		ProvisioningState: string(state),
		Epoch:             e,
		UpdatedAt:         pgxtype.Timestamptz(time.Now().UTC()),
	})
	if err != nil {
		return nil, s.fenced(ctx, s.q, err, "report provisioning state", botGRN)
	}
	return rowToBot(row)
}

// ReportRuntimeState records what the bot assigned at epoch reports
// about itself.
func (s *ExecutionStore) ReportRuntimeState(ctx context.Context, botGRN grn.GRN, epoch int, state bot.RuntimeState, fence bot.Fencing) (*bot.Bot, error) {
	e, err := narrowEpoch(epoch)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	answer, err := q.AdmitExecution(ctx, db.AdmitExecutionParams{
		BotGrn:    fence.Bot.String(),
		TokenHash: fence.TokenBytes(),
		Serial:    fence.Credential.Serial,
		NotBefore: pgxtype.Timestamptz(fence.Credential.NotBefore),
		NotAfter:  pgxtype.Timestamptz(fence.Credential.NotAfter),
	})
	if err != nil {
		return nil, errorx.Wrap(err, "report runtime state: admit", errorx.KindUnavailable)
	}
	if err := bot.ExecutionAdmission(answer).Err(); err != nil {
		return nil, err
	}
	row, err := q.ReportBotRuntimeState(ctx, db.ReportBotRuntimeStateParams{
		Grn:          botGRN.String(),
		RuntimeState: string(state),
		Epoch:        e,
		UpdatedAt:    pgxtype.Timestamptz(time.Now().UTC()),
	})
	if err != nil {
		// The answer is read in the same transaction: no second
		// connection is asked for while the fence is held.
		return nil, s.fenced(ctx, q, err, "report runtime state", botGRN)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return rowToBot(row)
}

// ReportPlacedPresence records what a declared bot is doing, in the
// organization its declaration places it in.
func (s *ExecutionStore) ReportPlacedPresence(ctx context.Context, botGRN grn.GRN, doing presence.Doing) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	org, err := s.q.WithTx(tx).PlacedBotOrg(ctx, botGRN.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return bot.ErrBotNotFound
	}
	if err != nil {
		return errorx.Wrap(err, "report presence: placed bot", errorx.KindUnavailable)
	}
	orgGRN, err := grn.Parse(org)
	if err != nil {
		return errorx.Wrap(err, "report presence: bot org grn", errorx.KindInternal)
	}
	if err := presencepg.Report(ctx, tx, presence.BotWord(orgGRN, botGRN, doing), time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return nil
}

// ReportPresence records what the bot assigned at epoch is doing. The
// execution fence admits it first and the epoch fences it, in the one
// transaction, as ReportRuntimeState does; a report that only repeats
// the last too soon writes nothing, which is no error.
func (s *ExecutionStore) ReportPresence(ctx context.Context, botGRN grn.GRN, epoch int, doing presence.Doing, fence bot.Fencing) error {
	e, err := narrowEpoch(epoch)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	answer, err := q.AdmitExecution(ctx, db.AdmitExecutionParams{
		BotGrn:    fence.Bot.String(),
		TokenHash: fence.TokenBytes(),
		Serial:    fence.Credential.Serial,
		NotBefore: pgxtype.Timestamptz(fence.Credential.NotBefore),
		NotAfter:  pgxtype.Timestamptz(fence.Credential.NotAfter),
	})
	if err != nil {
		return errorx.Wrap(err, "report presence: admit", errorx.KindUnavailable)
	}
	if err := bot.ExecutionAdmission(answer).Err(); err != nil {
		return err
	}
	org, err := q.AssignedBotOrg(ctx, db.AssignedBotOrgParams{Grn: botGRN.String(), Epoch: e})
	if err != nil {
		return s.fenced(ctx, q, err, "report presence", botGRN)
	}
	orgGRN, err := grn.Parse(org)
	if err != nil {
		return errorx.Wrap(err, "report presence: bot org grn", errorx.KindInternal)
	}
	if err := presencepg.Report(ctx, tx, presence.BotWord(orgGRN, botGRN, doing), time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return nil
}

// narrowEpoch converts a reported epoch to the width of the `epoch`
// column. The module converts to a sqlc parameter without checking;
// here the value decides the fence, and one that truncates onto the
// live epoch would be accepted.
func narrowEpoch(epoch int) (int32, error) {
	e := int32(epoch)
	if int(e) != epoch {
		return 0, bot.ErrStaleEpoch
	}
	return e, nil
}

// fenced says why a state report matched no row: the bot is gone, or
// the epoch is not the one it is assigned at.
func (s *ExecutionStore) fenced(ctx context.Context, q *db.Queries, err error, op string, botGRN grn.GRN) error {
	if !errors.Is(err, pgx.ErrNoRows) {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if _, getErr := q.GetBot(ctx, botGRN.String()); getErr != nil {
		return pgxerr.Classify(getErr, op, bot.ErrBotNotFound, nil)
	}
	return bot.ErrStaleEpoch
}

// rowToBot converts a sqlc row into the domain aggregate. A stored
// value that no longer parses is data corruption, hence internal.
func rowToBot(row db.Bot) (*bot.Bot, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "bot grn", errorx.KindInternal)
	}
	orgGRN, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "bot org grn", errorx.KindInternal)
	}
	if err := bot.ValidateOwnership(g, orgGRN); err != nil {
		return nil, errorx.Wrap(err, "stored bot", errorx.KindInternal)
	}
	provisioning, err := bot.ParseProvisioningState(row.ProvisioningState)
	if err != nil {
		return nil, errorx.Wrap(err, "provisioning state", errorx.KindInternal)
	}
	runtime, err := bot.ParseRuntimeState(row.RuntimeState)
	if err != nil {
		return nil, errorx.Wrap(err, "runtime state", errorx.KindInternal)
	}
	return &bot.Bot{
		GRN:               g,
		Organization:      orgGRN,
		ProvisioningState: provisioning,
		RuntimeState:      runtime,
		CreatedAt:         row.CreatedAt.Time,
		UpdatedAt:         row.UpdatedAt.Time,
		ProvisioningSince: row.ProvisioningSince.Time,
		RuntimeSince:      row.RuntimeSince.Time,
		Name:              bot.Name(row.Name.String),
		ContactPublic:     row.ContactPublic,
	}, nil
}

// Rename sets or clears the bot's name.
func (s *ExecutionStore) Rename(ctx context.Context, g grn.GRN, name *bot.Name) (*bot.Bot, error) {
	params := db.RenameBotParams{Grn: g.String()}
	if name != nil {
		params.Name = pgtype.Text{String: string(*name), Valid: true}
	}
	row, err := s.q.RenameBot(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "rename bot", bot.ErrBotNotFound, nil)
	}
	return rowToBot(row)
}

// SetContactPublic sets whether the bot's contact is public.
func (s *ExecutionStore) SetContactPublic(ctx context.Context, g grn.GRN, public bool) (*bot.Bot, error) {
	row, err := s.q.SetBotContactPublic(ctx, db.SetBotContactPublicParams{Grn: g.String(), ContactPublic: public})
	if err != nil {
		return nil, pgxerr.Classify(err, "set bot contact", bot.ErrBotNotFound, nil)
	}
	return rowToBot(row)
}

// CountByOrg counts the organization's bots, which deleting the
// organization removes with it.
func (s *ExecutionStore) CountByOrg(ctx context.Context, orgGRN grn.GRN) (bot.OrgCounts, error) {
	count, err := s.q.CountBotsByOrg(ctx, orgGRN.String())
	if err != nil {
		return bot.OrgCounts{}, pgxerr.Classify(err, "count bots by org", nil, nil)
	}
	return bot.OrgCounts{Bots: int(count)}, nil
}

// Compile-time check that ExecutionStore satisfies bot.Store.
var _ bot.ExecutionStore = (*ExecutionStore)(nil)

// SearchByOrg returns the organization's bots whose identifier or
// name holds n, ordered by GRN.
func (s *ExecutionStore) SearchByOrg(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*bot.Bot, error) {
	rows, err := s.q.SearchBotsByOrg(ctx, db.SearchBotsByOrgParams{
		OrgGrn:    orgGRN.String(),
		Pattern:   pgxtype.Contains(n.Text()),
		IDPattern: grn.New(orgGRN.Identifier, bot.ServiceType, pgxtype.Contains(n.Text())).String(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "search bots", nil, nil)
	}
	found := make([]*bot.Bot, 0, len(rows))
	for _, row := range rows {
		a, err := rowToBot(row)
		if err != nil {
			return nil, err
		}
		found = append(found, a)
	}
	return found, nil
}

// limit converts a list filter's limit: 0 means "no limit" (SQL NULL).
func limit(n int) pgtype.Int4 {
	if n <= 0 {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(n), Valid: true}
}

// ListEvents returns a bot's latest changes of state, newest first.
func (s *ExecutionStore) ListEvents(ctx context.Context, g grn.GRN, f listfilter.Filter) ([]bot.Event, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	id, err := pgxtype.AfterInt64(f.After)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListBotEvents(ctx, db.ListBotEventsParams{
		BotGrn: g.String(), AfterAt: at, AfterID: id, RowLimit: pgxtype.Rows(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list bot events", nil, nil)
	}
	out := make([]bot.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, bot.Event{
			ID: row.ID, At: row.At.Time, Kind: bot.EventKind(row.Kind), State: row.State, Previous: row.Previous,
		})
	}
	return out, nil
}
