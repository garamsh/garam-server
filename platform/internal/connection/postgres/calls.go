package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/connection/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// Calls implements connection.CallStore.
type Calls struct {
	pool *pgxpool.Pool
	keys sealedtext.KeySpace
	// logger hears what the store could not keep.
	logger *slog.Logger
}

var _ connection.CallStore = (*Calls)(nil)

// NewCalls answers the store of calls, sealed under keys.
func NewCalls(pool *pgxpool.Pool, keys sealedtext.KeySpace) *Calls {
	return &Calls{pool: pool, keys: keys, logger: slog.New(slog.DiscardHandler)}
}

// WithLogger has s say to logger what it could not keep.
func (s *Calls) WithLogger(logger *slog.Logger) *Calls {
	s.logger = logger
	return s
}

// Bytes answers what the answers kept for org take of its storage
// (ADR-0477 decision 13).
func (s *Calls) Bytes(ctx context.Context, org grn.GRN) (int64, error) {
	n, err := db.New(s.pool).AnswerBytes(ctx, org.String())
	return n, pgxerr.Classify(err, "read what kept answers take", nil, nil)
}

// Run implements connection.CallStore.
func (s *Calls) Run(ctx context.Context, org, bot grn.GRN, run uuid.UUID, last bool) (connection.CallRun, error) {
	var out connection.CallRun
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		out, err = lockRun(ctx, db.New(tx), org, bot, run, last)
		return err
	})
	if errors.Is(err, botrun.ErrOver) {
		return connection.CallRun{}, err
	}
	return out, pgxerr.Classify(err, "read the run of a call", nil, nil)
}

// lockRun answers a run that has neither ended, but by itself where last is
// set, nor been told to stop, held until the transaction ends.
func lockRun(ctx context.Context, q *db.Queries, org, bot grn.GRN, run uuid.UUID, last bool) (connection.CallRun, error) {
	row, err := q.LockRunOfCall(ctx, db.LockRunOfCallParams{Last: last, ID: uid(run), OrgGrn: org.String(), BotGrn: bot.String()})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.Over) {
		return connection.CallRun{}, botrun.ErrOver
	}
	if err != nil {
		return connection.CallRun{}, err
	}
	askers, err := q.ListRunAskers(ctx, uid(run))
	if err != nil {
		return connection.CallRun{}, err
	}
	out := connection.CallRun{ID: run, Turn: row.TurnID.Bytes}
	if out.Askers, err = parsed(askers); err != nil {
		return connection.CallRun{}, err
	}
	out.ForPerson = botrun.Kind(row.Kind).ForPerson(row.ByPerson, out.Askers)
	return out, nil
}

// ForPerson implements connection.CallStore.
func (s *Calls) ForPerson(ctx context.Context, org, bot grn.GRN, run uuid.UUID) (bool, error) {
	q := db.New(s.pool)
	row, err := q.GetRunOfCall(ctx, db.GetRunOfCallParams{ID: uid(run), OrgGrn: org.String(), BotGrn: bot.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, pgxerr.Classify(err, "read the run of a call", nil, nil)
	}
	askers, err := q.ListRunAskers(ctx, uid(run))
	if err != nil {
		return false, pgxerr.Classify(err, "read who asked for a run", nil, nil)
	}
	who, err := parsed(askers)
	if err != nil {
		return false, err
	}
	return botrun.Kind(row.Kind).ForPerson(row.ByPerson, who), nil
}

// Owner implements connection.CallStore.
func (s *Calls) Owner(ctx context.Context, org, bot grn.GRN) (grn.GRN, error) {
	owner, err := db.New(s.pool).RegistrationOwner(ctx, db.RegistrationOwnerParams{BotGrn: bot.String(), OrgGrn: org.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return grn.GRN{}, nil
	}
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "read the owner of a bot", nil, nil)
	}
	return grn.Parse(owner)
}

// OpenAsks implements connection.CallStore.
func (s *Calls) OpenAsks(ctx context.Context, org, bot grn.GRN) (int, error) {
	n, err := db.New(s.pool).CountOpenAsks(ctx, db.CountOpenAsksParams{OrgGrn: org.String(), BotGrn: bot.String()})
	return int(n), pgxerr.Classify(err, "count a bot's asks", nil, nil)
}

// Add implements connection.CallStore.
func (s *Calls) Add(ctx context.Context, c connection.Call, answerer grn.GRN) (connection.Call, bool, error) {
	contents, err := json.Marshal(c.Contents)
	if err != nil {
		return connection.Call{}, false, err
	}
	added := c
	err = s.keys.WithSpaceKeys(ctx, "add a connection call", func(tx pgx.Tx, keys seal.Keys) error {
		q := db.New(tx)
		sealed, err := sealedtext.Seal(ctx, keys, at(c, connection.ColumnCallAsked), string(contents))
		if err != nil {
			return err
		}
		run, err := lockRun(ctx, q, c.Org, c.Bot, c.Run, c.Request == c.Run)
		if err != nil {
			return err
		}
		if run.ForPerson != c.ForPerson {
			return connection.ErrJudgedStale
		}
		value, err := q.LockGift(ctx, db.LockGiftParams{OrgGrn: c.Org.String(), Name: c.Connection, BotGrn: c.Bot.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return connection.ErrNotGiven
		}
		if err != nil {
			return err
		}
		// What was judged is what the locked row says, or it is judged
		// again.
		judged := connection.ValueAllow
		if !answerer.IsZero() && !c.Anyway {
			judged = connection.ValueAsk
		}
		if connection.Value(value) != judged {
			return connection.ErrJudgedStale
		}
		if !answerer.IsZero() {
			if err := q.LockAsksOf(ctx, c.Bot.String()); err != nil {
				return err
			}
			open, err := q.CountOpenAsks(ctx, db.CountOpenAsksParams{OrgGrn: c.Org.String(), BotGrn: c.Bot.String()})
			if err != nil {
				return err
			}
			if open >= connection.MaxOpenAsks {
				return connection.ErrTooManyAsks
			}
			// Read under the bot's lock, which a naming of another waits
			// for, so the row goes to who answers at the commit.
			now, _, err := answererOf(ctx, tx, q, c.Org, c.Bot)
			if err != nil {
				return err
			}
			if now != answerer {
				return connection.ErrJudgedStale
			}
		}
		askedAt, err := q.AddCall(ctx, db.AddCallParams{
			ID: uid(c.ID), OrgGrn: c.Org.String(), BotGrn: c.Bot.String(), Connection: c.Connection,
			Provider: c.Provider, ConnectionNumber: int64(c.Number), Tool: c.Tool, RunID: uid(c.Run),
			TurnID: pgtype.UUID{Bytes: run.Turn, Valid: run.Turn != uuid.Nil}, RequestID: uid(c.Request),
			Askers: texts(run.Askers), WasAsked: c.Asked, State: string(c.State),
			Handovers: int32(c.Handovers), //nolint:gosec // 0 or 1
			Digest:    c.Digest, Asked: sealed.Sealed, KeyVersion: pgtype.Int4{Int32: sealed.Version, Valid: true},
		})
		if err != nil {
			return err
		}
		added.Turn, added.Askers, added.AskedAt = run.Turn, run.Askers, askedAt.Time
		if answerer.IsZero() {
			return nil
		}
		return q.AddCallInboxRow(ctx, db.AddCallInboxRowParams{OwnerGrn: answerer.String(), OrgGrn: c.Org.String(),
			Link: c.Bot.String(), OfID: uid(c.ID)})
	})
	var taken *pgconn.PgError
	if errors.As(err, &taken) && taken.ConstraintName == "connection_calls_org_grn_bot_grn_request_id_key" {
		had, found, err := s.ByRequest(ctx, c.Org, c.Bot, c.Request)
		if err == nil && !found {
			err = connection.ErrRequestReused
		}
		return had, false, err
	}
	if errors.Is(err, botrun.ErrOver) || errors.Is(err, connection.ErrTooManyAsks) || errors.Is(err, connection.ErrNotGiven) ||
		errors.Is(err, connection.ErrJudgedStale) {
		return connection.Call{}, false, err
	}
	if err != nil {
		return connection.Call{}, false, pgxerr.Classify(err, "add a connection call", nil, nil)
	}
	return added, true, nil
}

// Get implements connection.CallStore.
func (s *Calls) Get(ctx context.Context, org grn.GRN, id uuid.UUID) (connection.Call, error) {
	return s.one(ctx, func(q *db.Queries) (db.ConnectionCall, error) {
		return q.GetCall(ctx, db.GetCallParams{OrgGrn: org.String(), ID: uid(id)})
	})
}

// ByRequest implements connection.CallStore.
func (s *Calls) ByRequest(ctx context.Context, org, bot grn.GRN, request uuid.UUID) (connection.Call, bool, error) {
	c, err := s.one(ctx, func(q *db.Queries) (db.ConnectionCall, error) {
		return q.CallOfRequest(ctx, db.CallOfRequestParams{OrgGrn: org.String(), BotGrn: bot.String(), RequestID: uid(request)})
	})
	if errors.Is(err, connection.ErrNoCall) {
		return connection.Call{}, false, nil
	}
	return c, err == nil, err
}

// Calls implements connection.CallStore.
func (s *Calls) Calls(ctx context.Context, org grn.GRN, ids []uuid.UUID) (map[uuid.UUID]connection.Call, error) {
	out := make(map[uuid.UUID]connection.Call, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	wanted := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		wanted[i] = uid(id)
	}
	err := s.keys.WithSpaceKeys(ctx, "read connection calls", func(tx pgx.Tx, keys seal.Keys) error {
		rows, err := db.New(tx).GetCalls(ctx, db.GetCallsParams{OrgGrn: org.String(), Ids: wanted})
		if err != nil {
			return err
		}
		for _, row := range rows {
			c, err := opened(ctx, keys, row)
			if err != nil {
				return err
			}
			out[c.ID] = c
		}
		return nil
	})
	return out, pgxerr.Classify(err, "read connection calls", nil, nil)
}

// one reads a row and opens what it keeps sealed.
func (s *Calls) one(ctx context.Context, read func(*db.Queries) (db.ConnectionCall, error)) (connection.Call, error) {
	var out connection.Call
	err := s.keys.WithSpaceKeys(ctx, "read a connection call", func(tx pgx.Tx, keys seal.Keys) error {
		row, err := read(db.New(tx))
		if err != nil {
			return err
		}
		out, err = opened(ctx, keys, row)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return connection.Call{}, connection.ErrNoCall
	}
	return out, pgxerr.Classify(err, "read a connection call", nil, nil)
}

func opened(ctx context.Context, keys seal.Keys, row db.ConnectionCall) (connection.Call, error) {
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return connection.Call{}, err
	}
	bot, err := grn.Parse(row.BotGrn)
	if err != nil {
		return connection.Call{}, err
	}
	out := connection.Call{
		ID: row.ID.Bytes, Org: org, Bot: bot, Connection: row.Connection, Provider: row.Provider,
		Number: int(row.ConnectionNumber), Tool: row.Tool, Run: row.RunID.Bytes, Turn: row.TurnID.Bytes,
		Request: row.RequestID.Bytes, Asked: row.WasAsked, State: connection.CallState(row.State),
		Reason: connection.Reason(row.Reason.String), Revision: int(row.Revision), Handovers: int(row.Handovers),
		Digest: row.Digest, AskedAt: row.AskedAt.Time, EndedAt: row.EndedAt.Time,
	}
	if out.Askers, err = parsed(row.Askers); err != nil {
		return connection.Call{}, err
	}
	if row.AnsweredBy.Valid {
		if out.AnsweredBy, err = grn.Parse(row.AnsweredBy.String); err != nil {
			return connection.Call{}, err
		}
	}
	var kept []sealedtext.Kept
	for _, column := range []struct {
		name  string
		value []byte
	}{{connection.ColumnCallAsked, row.Asked}, {connection.ColumnCallAnswered, row.Answered}} {
		if column.value != nil {
			p := at(out, column.name)
			kept = append(kept, sealedtext.Kept{Org: p.Org, ID: p.ID, Column: p.Column, Row: p.Row,
				Sealed: column.value, Version: row.KeyVersion.Int32})
		}
	}
	texts, err := sealedtext.Open(ctx, keys, kept...)
	if err != nil {
		return connection.Call{}, err
	}
	for i, t := range texts {
		if t.Unreadable {
			continue
		}
		var into any = &out.Result
		if kept[i].Column == connection.ColumnCallAsked {
			out.Contents = &connection.Contents{}
			into = out.Contents
		}
		if err := json.Unmarshal([]byte(t.Text), into); err != nil {
			return connection.Call{}, err
		}
	}
	return out, nil
}

// at is where a call's sealed value is kept.
func at(c connection.Call, column string) sealedtext.Place {
	return sealedtext.Place{Org: c.Org.String(), ID: c.ID, Column: column, Row: c.ID.String()}
}

// Press implements connection.CallStore.
func (s *Calls) Press(ctx context.Context, c connection.Call, to connection.Pressing) (bool, error) {
	n, err := db.New(s.pool).PressCall(ctx, db.PressCallParams{
		State: string(to.State), Reason: text(string(to.Reason)), AnsweredBy: to.By.String(),
		OrgGrn: c.Org.String(), ID: uid(c.ID), Revision: int64(c.Revision),
	})
	if n == 1 {
		s.tellAnswered(ctx, c.Run)
	}
	return n == 1, pgxerr.Classify(err, "press a connection call", nil, nil)
}

// Settle implements connection.CallStore. Both values are sealed anew,
// since a row has one key version.
func (s *Calls) Settle(ctx context.Context, c connection.Call) (bool, error) {
	contents, err := json.Marshal(c.Contents)
	if err != nil {
		return false, err
	}
	result, err := json.Marshal(c.Result)
	if err != nil {
		return false, err
	}
	var written bool
	err = s.keys.WithSpaceKeys(ctx, "settle a connection call", func(tx pgx.Tx, keys seal.Keys) error {
		asked, err := sealedtext.Seal(ctx, keys, at(c, connection.ColumnCallAsked), string(contents))
		if err != nil {
			return err
		}
		answered, err := sealedtext.Seal(ctx, keys, at(c, connection.ColumnCallAnswered), string(result))
		if err != nil {
			return err
		}
		// A row the sweep made unclear since it was read is a revision on,
		// and its handing over still this one.
		now, err := db.New(tx).GetCall(ctx, db.GetCallParams{OrgGrn: c.Org.String(), ID: uid(c.ID)})
		if err != nil {
			return err
		}
		n, err := db.New(tx).SettleCall(ctx, db.SettleCallParams{
			State: string(c.State), Reason: text(string(c.Reason)), Asked: asked.Sealed, Answered: answered.Sealed,
			KeyVersion: pgtype.Int4{Int32: asked.Version, Valid: true}, OrgGrn: c.Org.String(), ID: uid(c.ID),
			Handovers: int32(c.Handovers), Revision: now.Revision, //nolint:gosec // a count
		})
		written = n == 1
		return err
	})
	if written {
		s.tellAnswered(ctx, c.Run)
	}
	return written, pgxerr.Classify(err, "settle a connection call", nil, nil)
}

// tellAnswered writes the bot's rows of the run's calls where none is
// open any more. It is asked after the change is committed, so that of
// the last two one sees both. The change stands where it fails, and
// [Calls.Sweep] writes what it did not of those that ended within the
// hour.
func (s *Calls) tellAnswered(ctx context.Context, run uuid.UUID) {
	kept, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepWithin)
	defer cancel()
	if err := db.New(s.pool).AddAnsweredRows(kept, []pgtype.UUID{uid(run)}); err != nil {
		s.logger.ErrorContext(ctx, "a bot was not told what its asks came to",
			slog.String("run", run.String()), slog.String("error", err.Error()))
	}
}

// RunBegunFor implements connection.CallStore.
func (s *Calls) RunBegunFor(ctx context.Context, run, call uuid.UUID) (bool, error) {
	is, err := db.New(s.pool).RunBegunForCall(ctx, db.RunBegunForCallParams{RunID: uid(run), CallID: uid(call)})
	return is, pgxerr.Classify(err, "read what a run was begun for", nil, nil)
}

// CancelOfRunAskerGone cancels in tx the calls that wait in the run,
// which is about to be told to stop for who asked in it.
func CancelOfRunAskerGone(ctx context.Context, tx pgx.Tx, run uuid.UUID) error {
	err := db.New(tx).CancelCallsOfRunAskerGone(ctx, uid(run))
	return pgxerr.Classify(err, "cancel the calls of an asker gone", nil, nil)
}

// Refusal implements connection.CallStore.
func (s *Calls) Refusal(ctx context.Context, c connection.Call, owner grn.GRN) (connection.Reason, error) {
	people := texts(c.Askers)
	if !owner.IsZero() {
		people = append(people, owner.String())
	}
	row, err := db.New(s.pool).PressStanding(ctx, db.PressStandingParams{
		RunID: uid(c.Run), TurnID: pgtype.UUID{Bytes: c.Turn, Valid: c.Turn != uuid.Nil},
		OrgGrn: c.Org.String(), BotGrn: c.Bot.String(), People: people,
	})
	switch {
	case err != nil:
		return "", pgxerr.Classify(err, "read whether a call's work stands", nil, nil)
	case row.Stopped:
		return connection.ReasonStopped, nil
	case row.ChatGone:
		return connection.ReasonChatDeleted, nil
	case row.BotGone:
		return connection.ReasonBotGone, nil
	case row.AskerGone:
		return connection.ReasonAskerGone, nil
	}
	return "", nil
}

// InboxRows implements connection.CallStore.
func (s *Calls) InboxRows(ctx context.Context, org, owner grn.GRN, l connection.InboxListing) ([]connection.InboxRow, error) {
	after := pgtype.Timestamptz{Time: l.After, Valid: !l.After.IsZero()}
	afterID := pgtype.UUID{Bytes: l.AfterRow, Valid: !l.After.IsZero()}
	q := db.New(s.pool)
	var found []db.ListCallInboxLatestRow
	var err error
	if l.Bot.IsZero() {
		found, err = q.ListCallInboxLatest(ctx, db.ListCallInboxLatestParams{
			Who: owner.String(), OrgGrn: org.String(), Done: l.Done, Unread: l.Unread, Started: optionalBool(l.Started),
			AfterAt: after, AfterID: afterID,
			Most: int32(l.Max), PerBot: int64(l.PerBot), //nolint:gosec // a page's size
		})
	} else {
		var of []db.ListCallInboxOfBotRow
		of, err = q.ListCallInboxOfBot(ctx, db.ListCallInboxOfBotParams{
			Who: owner.String(), OrgGrn: org.String(), BotGrn: l.Bot.String(), Done: l.Done, Unread: l.Unread,
			Started: optionalBool(l.Started),
			AfterAt: after, AfterID: afterID, Most: int32(l.Max), //nolint:gosec // a page's size
		})
		for _, f := range of {
			found = append(found, db.ListCallInboxLatestRow(f))
		}
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "list the calls of the Inbox", nil, nil)
	}
	out := make([]connection.InboxRow, len(found))
	for i, f := range found {
		bot, err := grn.Parse(f.BotGrn)
		if err != nil {
			return nil, pgxerr.Classify(err, "list the calls of the Inbox", nil, nil)
		}
		out[i] = connection.InboxRow{
			ID: f.ID.Bytes, Call: f.OfID.Bytes, Bot: bot, At: f.At.Time,
			Read: f.ReadAt.Valid, Done: f.DoneAt.Valid, Later: when(f.Later), BotThere: f.BotThere,
			Notice: connection.Notice(f.Notice.String), Connection: f.Subject.String,
			Started: f.Started, AskedOutside: f.AskedOutside,
		}
	}
	return out, nil
}

// OpenRows implements connection.CallStore.
func (s *Calls) OpenRows(ctx context.Context, org, owner grn.GRN) ([]connection.InboxRow, error) {
	found, err := db.New(s.pool).ListOpenCallRows(ctx, db.ListOpenCallRowsParams{Who: owner.String(), OrgGrn: org.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "count the calls of the Inbox", nil, nil)
	}
	out := make([]connection.InboxRow, len(found))
	for i, f := range found {
		bot, err := grn.Parse(f.BotGrn)
		if err != nil {
			return nil, pgxerr.Classify(err, "count the calls of the Inbox", nil, nil)
		}
		out[i] = connection.InboxRow{ID: f.ID.Bytes, Bot: bot, Done: f.DoneAt.Valid, Later: when(f.Later)}
	}
	return out, nil
}

func optionalBool(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

// when is t where it is set.
func when(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// Cards implements connection.CallStore.
func (s *Calls) Cards(ctx context.Context, org, person grn.GRN, l connection.CardListing) ([]connection.CardTurn, error) {
	var bot string
	if !l.Bot.IsZero() {
		bot = l.Bot.String()
	}
	found, err := db.New(s.pool).ListCallCards(ctx, db.ListCallCardsParams{
		OrgGrn: org.String(), PersonGrn: person.String(), BotGrn: bot, OpenOnly: l.Open,
		BeforeAt: pgtype.Timestamptz{Time: l.Before, Valid: !l.Before.IsZero()}, BeforeID: l.BeforeID,
		Most: int32(l.Max), //nolint:gosec // a page's size
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the cards of calls", nil, nil)
	}
	out := make([]connection.CardTurn, len(found))
	for i, f := range found {
		out[i] = connection.CardTurn{Call: f.ID.Bytes, Message: f.MessageID.Bytes}
	}
	return out, nil
}

// Name implements connection.CallStore.
func (s *Calls) Name(ctx context.Context, org, person grn.GRN) (string, error) {
	name, err := db.New(s.pool).GetMemberNickname(ctx, db.GetMemberNicknameParams{OrgGrn: org.String(), UserGrn: person.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, pgxerr.Classify(err, "read a member's name", nil, nil)
}

// Read implements connection.CallStore.
func (s *Calls) Read(ctx context.Context, c connection.Call) error {
	err := db.New(s.pool).AddReadRecord(ctx, db.AddReadRecordParams{
		CallID: uid(c.ID), OrgGrn: c.Org.String(), BotGrn: c.Bot.String(), RunID: uid(c.Run),
		Connection: c.Connection, Tool: c.Tool, Outcome: string(c.State), Reason: text(string(c.Reason)),
		Provider: text(c.Provider), TurnID: pgtype.UUID{Bytes: c.Turn, Valid: c.Turn != uuid.Nil},
	})
	return pgxerr.Classify(err, "record a connection read", nil, nil)
}

// Refused implements connection.CallStore.
func (s *Calls) Refused(ctx context.Context, c connection.Call) error {
	err := db.New(s.pool).AddRefusedRecord(ctx, db.AddRefusedRecordParams{
		CallID: uid(c.ID), OrgGrn: c.Org.String(), BotGrn: c.Bot.String(), RunID: uid(c.Run),
		Connection: c.Connection, Tool: c.Tool, Reads: c.Reads, Outcome: string(c.State),
		Reason: text(string(c.Reason)),
	})
	return pgxerr.Classify(err, "record a refused connection call", nil, nil)
}

// Sweep implements connection.CallStore. One step that fails leaves the
// others their turn.
func (s *Calls) Sweep(ctx context.Context) error {
	q := db.New(s.pool)
	var failed []error
	for _, step := range []struct {
		what string
		run  func(context.Context, pgtype.Interval) (int64, error)
		age  time.Duration
	}{
		{"sweep calls handed over", q.SweepHanding, connection.HandingFor},
		{"lapse asks", q.SweepWaiting, connection.AskLapses},
		{"end unsettled calls", q.SweepUnsettled, connection.AskLapses},
		{"delete what calls said", q.SweepContents, connection.ContentsKept},
	} {
		if _, err := step.run(ctx, interval(step.age)); err != nil {
			failed = append(failed, pgxerr.Classify(err, step.what, nil, nil))
		}
	}
	runs, err := q.ListRunsAnsweredOfLate(ctx)
	if err == nil {
		err = q.AddAnsweredRows(ctx, runs)
	}
	if err != nil {
		failed = append(failed, pgxerr.Classify(err, "tell bots what their asks came to", nil, nil))
	}
	return errors.Join(failed...)
}
