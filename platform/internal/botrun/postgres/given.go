package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// Holds reports whether a switch holds what starts by itself for bot of
// org, and keeps it as it is until tx ends. keys are tx's own. It is
// asked before tx locks a turn.
type Holds func(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error)

// SpaceKeys runs a transaction with the space keys.
type SpaceKeys interface {
	WithSpaceKeys(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.Keys) error) error
}

// WithHolds answers the store with the switches its hand-outs and
// beginnings of given work ask.
func (s *Store) WithHolds(keys SpaceKeys, h Holds) *Store {
	out := *s
	out.keys, out.holds = keys, h
	return &out
}

// asking runs fn in one transaction. held answers for a switch in that
// transaction, and with no switches nothing is held.
func (s *Store) asking(
	ctx context.Context, what string, bot grn.GRN,
	fn func(tx pgx.Tx, held func() (bool, error)) error,
) error {
	if s.holds == nil {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return fn(tx, func() (bool, error) { return false, nil })
		})
	}
	return s.keys.WithSpaceKeys(ctx, what, func(tx pgx.Tx, keys seal.Keys) error {
		return fn(tx, func() (bool, error) { return s.holds(ctx, tx, keys, grn.Org(bot.Organization), bot) })
	})
}

// Given is the run of given work to open.
type Given struct {
	Org    string
	Bot    grn.GRN
	Task   uuid.UUID
	Rows   []uuid.UUID
	Askers []string
	Depth  int
}

// BeginGiven makes, in tx, the turn and the run of g, and marks its rows
// started. It is [botrun.ErrTooMany] past a limit of l. The caller holds
// the task's row for update, and has asked of every asker.
func BeginGiven(ctx context.Context, tx pgx.Tx, g Given, l botrun.Limits) error {
	q := db.New(tx)
	if err := q.LockStartsOf(ctx, g.Org); err != nil {
		return pgxerr.Classify(err, "lock the starts of an organization", nil, nil)
	}
	if err := within(ctx, q, g, l); err != nil {
		return err
	}
	turn, err := q.NewGivenTurn(ctx, db.NewGivenTurnParams{OrgGrn: g.Org, BotGrn: g.Bot.String()})
	if err != nil {
		return pgxerr.Classify(err, "make a turn of given work", nil, nil)
	}
	task := pgtype.UUID{Bytes: g.Task, Valid: true}
	conversation, err := conversation(ctx, q, g, task)
	if err != nil {
		return err
	}
	run, err := q.NewGivenRun(ctx, db.NewGivenRunParams{
		OrgGrn: g.Org, BotGrn: g.Bot.String(), TurnID: turn, TaskID: task, Conversation: conversation, Depth: int32(g.Depth),
	})
	if err != nil {
		return pgxerr.Classify(err, "begin the run of given work", botrun.ErrNotFound, nil)
	}
	for _, who := range g.Askers {
		if err := q.AddAsker(ctx, db.AddAskerParams{RunID: run, WhoGrn: who}); err != nil {
			return pgxerr.Classify(err, "keep who asked for a run", nil, nil)
		}
	}
	for _, row := range g.Rows {
		if err := q.KeepRunRow(ctx, db.KeepRunRowParams{RunID: run, RowID: pgtype.UUID{Bytes: row, Valid: true}}); err != nil {
			return pgxerr.Classify(err, "keep what a run was started for", nil, nil)
		}
	}
	return pgxerr.Classify(q.StartRunRows(ctx, run), "mark the rows started", nil, nil)
}

// within counts the starts of the last hour against l.
func within(ctx context.Context, q *db.Queries, g Given, l botrun.Limits) error {
	org, err := q.StartsOfOrg(ctx, g.Org)
	if err != nil {
		return pgxerr.Classify(err, "count the starts", nil, nil)
	}
	bot, err := q.StartsOfBot(ctx, g.Bot.String())
	if err != nil {
		return pgxerr.Classify(err, "count the starts", nil, nil)
	}
	if org.Many >= int64(l.Org) {
		return past(botrun.ErrTooMany, org.Oldest.Time)
	}
	if bot.Many >= int64(l.Bot) {
		return past(botrun.ErrTooMany, bot.Oldest.Time)
	}
	for _, who := range g.Askers {
		n, err := q.StartsOfAsker(ctx, db.StartsOfAskerParams{BotGrn: g.Bot.String(), WhoGrn: who})
		if err != nil {
			return pgxerr.Classify(err, "count the starts", nil, nil)
		}
		if n.Many >= int64(l.Asker) {
			return past(botrun.ErrTooManyAsked, n.Oldest.Time)
		}
	}
	return nil
}

// conversation is the name of the one the run goes on in: the latest on
// the task where everybody who asks now asked in every run of it and
// none of them is marked, and else a new one (garam ADR-0481 decisions 6
// and 9).
func conversation(ctx context.Context, q *db.Queries, g Given, task pgtype.UUID) (string, error) {
	runs, err := q.ConversationRuns(ctx, db.ConversationRunsParams{OrgGrn: g.Org, BotGrn: g.Bot.String(), TaskID: task})
	if err != nil {
		return "", pgxerr.Classify(err, "read the conversation of a task", nil, nil)
	}
	name := ""
	for _, r := range runs {
		if r.Outside || !allIn(g.Askers, r.Askers) {
			return uuid.NewString(), nil
		}
		name = r.Conversation.String
	}
	if name == "" {
		name = uuid.NewString()
	}
	return name, nil
}

// allIn reports whether each of who is among in.
func allIn(who, in []string) bool {
	return !slices.ContainsFunc(who, func(a string) bool { return !slices.Contains(in, a) })
}

// Placed reports whether the instance bot is placed on names its runs,
// without which it is handed no given work.
func (s *Store) Placed(ctx context.Context, bot grn.GRN) (bool, error) {
	named, err := s.q.BotsInstanceNamesRuns(ctx, bot.String())
	return named, pgxerr.Classify(err, "read whether a bot's runs are named", nil, nil)
}

// Claim hands holder the oldest turn of given work of bot that
// waited at least waited and did not begin, with a run for this
// hand-out, or answers botrun.ErrNotFound.
func (s *Store) Claim(ctx context.Context, bot grn.GRN, holder string, lease time.Duration, waited time.Duration, l botrun.Limits) (botrun.Handed, error) {
	// Most polls find none, and ask no switch.
	if has, err := s.q.HasUnbegunTurn(ctx, bot.String()); err != nil {
		return botrun.Handed{}, pgxerr.Classify(err, "read whether a turn of given work waits", nil, nil)
	} else if !has {
		return botrun.Handed{}, botrun.ErrNotFound
	}
	for {
		out, took, err := s.claimOne(ctx, bot, holder, lease, waited, l)
		if err != nil || !took {
			return out, err
		}
	}
}

// claimOne is one try of [Store.Claim]. It takes back, and says so, a
// turn whose run garam stopped or whose task moved on since.
func (s *Store) claimOne(
	ctx context.Context, bot grn.GRN, holder string, lease, waited time.Duration, l botrun.Limits,
) (botrun.Handed, bool, error) {
	var out botrun.Handed
	var took bool
	err := s.asking(ctx, "claim a turn of given work", bot, func(tx pgx.Tx, held func() (bool, error)) error {
		q := s.q.WithTx(tx)
		took = false
		// The switches are asked first: a deletion of the organization
		// takes it before its tasks.
		if is, err := held(); err != nil {
			return err
		} else if is {
			return botrun.ErrNotFound
		}
		// The task is held from before who asked is read until the new
		// run is committed, so that no write to it is missed, and before
		// the turn, as a writer takes the two.
		if err := q.ShareWaitingTasks(ctx, bot.String()); err != nil {
			return pgxerr.Classify(err, "hold the tasks of what waits", nil, nil)
		}
		claim := uuid.New()
		row, err := q.ClaimGivenTurn(ctx, db.ClaimGivenTurnParams{
			ClaimID: pgtype.UUID{Bytes: claim, Valid: true}, Holder: pgtype.Text{String: holder, Valid: true},
			Lease: interval(lease), BotGrn: bot.String(), MaxAttempts: botrun.GivenAttempts, Waited: interval(waited),
		})
		if err != nil {
			return pgxerr.Classify(err, "claim a turn of given work", botrun.ErrNotFound, nil)
		}
		last, err := q.TurnRun(ctx, row.ID)
		if err != nil {
			return pgxerr.Classify(err, "read the run of a turn", botrun.ErrNotFound, nil)
		}
		moved, err := q.TaskMovedOn(ctx, last.ID)
		if err != nil {
			return pgxerr.Classify(err, "read the task of a run", botrun.ErrNotFound, nil)
		}
		if last.Told || moved {
			// Its rows wait again, to be weighed as things stand now.
			took = true
			return takeBack(ctx, q, row.ID)
		}
		run := last.ID
		if row.Attempts > 1 {
			// Each attempt is a start.
			who, err := q.RunAskers(ctx, last.ID)
			if err != nil {
				return pgxerr.Classify(err, "read who asked in a run", nil, nil)
			}
			if err := within(ctx, q, Given{Org: row.OrgGrn, Bot: bot, Askers: who}, l); err != nil {
				return err
			}
			if err := EndChat(ctx, tx, row.ID, botrun.EndedNotBegun); err != nil {
				return err
			}
			run, err = q.NewGivenRun(ctx, db.NewGivenRunParams{
				OrgGrn: row.OrgGrn, BotGrn: bot.String(), TurnID: row.ID, TaskID: last.TaskID,
				Conversation: last.Conversation.String, Depth: last.Depth,
			})
			if err != nil {
				return pgxerr.Classify(err, "begin the run of given work", botrun.ErrNotFound, nil)
			}
			if err := q.CopyAskers(ctx, db.CopyAskersParams{FromRun: last.ID, ToRun: run}); err != nil {
				return pgxerr.Classify(err, "keep who asked for a run", nil, nil)
			}
			if err := q.CopyRunRows(ctx, db.CopyRunRowsParams{FromRun: last.ID, ToRun: run}); err != nil {
				return pgxerr.Classify(err, "keep what a run was started for", nil, nil)
			}
		}
		out = botrun.Handed{
			Turn: uuid.UUID(row.ID.Bytes).String(), Claim: claim.String(), Run: uuid.UUID(run.Bytes).String(),
			Task: uuid.UUID(last.TaskID.Bytes).String(), Attempt: int(row.Attempts), At: row.CreatedAt.Time,
		}
		if out.Askers, err = q.RunAskers(ctx, run); err != nil {
			return pgxerr.Classify(err, "read who asked in a run", nil, nil)
		}
		facts, err := q.RunFacts(ctx, run)
		if err != nil {
			return pgxerr.Classify(err, "read what a run was started for", nil, nil)
		}
		out.Conversation, out.Continued, out.On = facts.Conversation, facts.Continued, facts.Link
		kinds, err := q.RunRowKinds(ctx, run)
		if err != nil {
			return pgxerr.Classify(err, "read what a run was started for", nil, nil)
		}
		for _, k := range kinds {
			if k.OfType == "comment" {
				out.Comments = int(k.Many)
			} else {
				out.Moves += int(k.Many)
			}
		}
		return nil
	})
	return out, took, err
}

// TakeBack undoes a turn of bot that is still held under claim, did not
// begin and no person stopped: its rows wait again, and neither it nor its runs are kept.
// Any other is left as it is.
func (s *Store) TakeBack(ctx context.Context, bot grn.GRN, turn, claim string) error {
	id, ok := parse(turn)
	if !ok {
		return botrun.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// The turn is locked first, as every stop locks it before its run.
		row, err := q.LockGivenTurn(ctx, db.LockGivenTurnParams{ID: id, BotGrn: bot.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, "read a turn of given work", nil, nil)
		}
		if botrun.Kind(row.Kind) != botrun.KindGiven || row.Begun || row.Completed || row.Stopped || claim != uuid.UUID(row.ClaimID.Bytes).String() {
			return nil
		}
		return takeBack(ctx, q, id)
	})
}

// takeBack drops the turn id, which the transaction of q has locked and
// which did not begin, with its runs.
func takeBack(ctx context.Context, q *db.Queries, id pgtype.UUID) error {
	if err := q.UnstartTurnRows(ctx, id); err != nil {
		return pgxerr.Classify(err, "have rows wait again", nil, nil)
	}
	if err := q.DeleteTurnRuns(ctx, id); err != nil {
		return pgxerr.Classify(err, "drop the runs of a turn", nil, nil)
	}
	return pgxerr.Classify(q.DeleteGivenTurn(ctx, id), "drop a turn of given work", nil, nil)
}

// BeginTurn keeps that bot began on the turn it holds under claim, where
// it may. A claim that is no longer the turn's is botrun.ErrState.
func (s *Store) BeginTurn(ctx context.Context, bot grn.GRN, turn, claim string, may func(askers []string) (bool, error)) (botrun.GivenStanding, error) {
	id, ok := parse(turn)
	if !ok {
		return botrun.GivenStanding{}, botrun.ErrNotFound
	}
	// may asks the policy service, which no lock waits for: it is asked
	// of who asked as read now, and the turn begins only where they are
	// still those.
	asked, err := s.q.TurnAskers(ctx, db.TurnAskersParams{TurnID: id, BotGrn: bot.String()})
	if err != nil {
		return botrun.GivenStanding{}, pgxerr.Classify(err, "read who asked in a run", nil, nil)
	}
	var allowed bool
	var mayErr error
	if len(asked) > 0 {
		allowed, mayErr = may(asked)
	}
	var out botrun.GivenStanding
	err = s.asking(ctx, "begin a turn of given work", bot, func(tx pgx.Tx, held func() (bool, error)) error {
		q := s.q.WithTx(tx)
		// Asked before the turn is locked, and answered after it is
		// known to be given work: a person's turn is no switch's.
		is, heldErr := held()
		row, err := q.LockGivenTurn(ctx, db.LockGivenTurnParams{ID: id, BotGrn: bot.String()})
		if err != nil {
			return pgxerr.Classify(err, "read a turn of given work", botrun.ErrNotFound, nil)
		}
		if botrun.Kind(row.Kind) == botrun.KindChat {
			return botrun.ErrTyped
		}
		if claim != uuid.UUID(row.ClaimID.Bytes).String() {
			return botrun.ErrState
		}
		if row.Completed {
			out.Gone = true
			return nil
		}
		run, err := q.TurnRun(ctx, id)
		if err != nil {
			return pgxerr.Classify(err, "read the run of a turn", botrun.ErrNotFound, nil)
		}
		if heldErr != nil {
			return heldErr
		}
		if is || !run.Open || run.Told || row.Stopped {
			out.Stop = true
			return nil
		}
		who, err := q.RunAskers(ctx, run.ID)
		if err != nil {
			return pgxerr.Classify(err, "read who asked in a run", nil, nil)
		}
		slices.Sort(who)
		slices.Sort(asked)
		same := slices.Equal(who, asked)
		if same && mayErr != nil {
			return mayErr
		}
		if !same || !allowed {
			out.Stop = true
			return nil
		}
		return pgxerr.Classify(q.BeginGivenTurn(ctx, id), "begin a turn of given work", nil, nil)
	})
	return out, err
}

// CompleteTurn ends the turn of no chat that bot answered: of given
// work, or of a wait made in it. It is botrun.ErrNotFound for any other
// turn.
func (s *Store) CompleteTurn(ctx context.Context, bot grn.GRN, turn, claim string) error {
	id, ok := parse(turn)
	if !ok {
		return botrun.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.LockGivenTurn(ctx, db.LockGivenTurnParams{ID: id, BotGrn: bot.String()})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && row.OfChat {
			return botrun.ErrNotFound
		}
		if err != nil {
			return pgxerr.Classify(err, "read a turn of given work", nil, nil)
		}
		if claim != "" && claim != uuid.UUID(row.ClaimID.Bytes).String() {
			return botrun.ErrState
		}
		return pgxerr.Classify(q.CompleteGivenTurn(ctx, id), "end a turn of given work", nil, nil)
	})
}

// EndLeft ends, as the bot polls, its turns of kind, which nobody typed,
// that began and were cut off, and sets aside those that did not begin
// in any of their attempts.
func (s *Store) EndLeft(ctx context.Context, bot grn.GRN, kind botrun.Kind) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cut, err := q.CutOffGivenTurns(ctx, db.CutOffGivenTurnsParams{BotGrn: bot.String(), Kind: string(kind)})
		if err != nil {
			return pgxerr.Classify(err, "read what was cut off", nil, nil)
		}
		spent, err := q.SpentGivenTurns(ctx, db.SpentGivenTurnsParams{BotGrn: bot.String(), Kind: string(kind), MaxAttempts: botrun.GivenAttempts})
		if err != nil {
			return pgxerr.Classify(err, "read what did not begin", nil, nil)
		}
		for i, turn := range append(cut, spent...) {
			how := botrun.EndedCutOff
			if i >= len(cut) {
				how = botrun.EndedSetAside
			}
			// The run ends first: the turn's completion would end it done.
			if err := EndChat(ctx, tx, turn, how); err != nil {
				return err
			}
			if err := q.CompleteGivenTurn(ctx, turn); err != nil {
				return pgxerr.Classify(err, "end a turn of given work", nil, nil)
			}
		}
		return nil
	})
}
