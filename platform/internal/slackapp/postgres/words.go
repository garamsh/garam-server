package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// Words implements slackapp.WordStore.
type Words struct {
	pool *pgxpool.Pool
	keys sealedtext.KeySpace
}

var _ slackapp.WordStore = (*Words)(nil)

// NewWords answers the store of what was written in Slack, sealed under
// keys.
func NewWords(pool *pgxpool.Pool, keys sealedtext.KeySpace) *Words {
	return &Words{pool: pool, keys: keys}
}

// wordsBatch is how many messages one transaction of the sweep deletes.
const wordsBatch = 200

// Hear implements slackapp.WordStore.
func (s *Words) Hear(ctx context.Context, h slackapp.Heard) (slackapp.Hearing, error) {
	const op = "keep what was written in slack"
	if time.Since(h.WrittenAt) >= slackapp.WordsKept {
		return slackapp.HeardNothing, nil
	}
	came := slackapp.HeardNothing
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) (err error) {
		came, err = hear(ctx, tx, keys, h)
		return err
	})
	if err != nil {
		return slackapp.HeardNothing, classified(err, op)
	}
	return came, nil
}

// hear is Hear in tx. What ends the workspace, the membership or the
// channel meanwhile waits for it, and deletes what it kept.
func hear(ctx context.Context, tx pgx.Tx, keys seal.Keys, h slackapp.Heard) (slackapp.Hearing, error) {
	const nothing = slackapp.HeardNothing
	q, org := db.New(tx), h.Workspace.Org.String()
	held, err := holdMessage(ctx, q, h.Workspace, h.Channel, h.TS)
	if err != nil {
		return nothing, err
	}
	channel := held.ID
	if !held.Given {
		if h.Callee != nil {
			return slackapp.HeardNoBot, nil
		}
		return nothing, nil
	}
	if _, err := q.HoldMember(ctx, db.HoldMemberParams{OrgGrn: org, UserGrn: h.Member.String()}); err != nil {
		return nothing, ignored(err)
	}
	if taken, err := q.MessageTaken(ctx, db.MessageTakenParams{ChannelID: channel, Ts: h.TS}); err != nil || taken {
		return nothing, err
	}
	thread, err := q.GetThread(ctx, db.GetThreadParams{ChannelID: channel, Thread: h.Thread})
	if ignored(err) != nil {
		return nothing, err
	}
	var call pgtype.UUID
	bot, called := "", false
	if h.Callee != nil {
		if bot, called, err = calleeOf(ctx, q, channel, thread.BotGrn, h); err != nil {
			return nothing, err
		}
	}
	if called {
		if thread.ID, err = q.CallInThread(ctx, db.CallInThreadParams{ChannelID: channel, Thread: h.Thread,
			BotGrn: bot, CalledAt: stamp(h.WrittenAt)}); err != nil {
			return nothing, err
		}
		if call, err = q.AddCall(ctx, db.AddCallParams{OrgGrn: org, UserGrn: h.Member.String(), BotGrn: bot,
			TeamID: h.Workspace.Team, Channel: h.Channel, Ts: h.TS, CalledAt: stamp(h.WrittenAt)}); err != nil {
			return nothing, err
		}
	}
	came := slackapp.HeardKept
	if h.Callee != nil && !called {
		came = slackapp.HeardNobody
	}
	if !thread.ID.Valid {
		if came == slackapp.HeardKept {
			came = nothing
		}
		return came, nil
	}
	id := uuid.New()
	said, err := sealedtext.Seal(ctx, keys, sealedtext.Place{Org: org, ID: id, Column: slackapp.ColumnSaid, Row: id.String()}, h.Said)
	if err != nil {
		return nothing, err
	}
	if err := q.AddWords(ctx, db.AddWordsParams{ID: uid(id), OrgGrn: org, ChannelID: channel, ThreadID: thread.ID, Ts: h.TS,
		UserGrn: h.Member.String(), CallID: call, Said: said.Sealed, KeyVersion: said.Version, LeftOut: h.LeftOut,
		WrittenAt: stamp(h.WrittenAt), GoesAt: stamp(h.WrittenAt.Add(slackapp.WordsKept))}); err != nil || !called {
		return came, err
	}
	if err := q.PutInInbox(ctx, db.PutInInboxParams{BotGrn: bot, OrgGrn: org, ThreadID: thread.ID, CallID: call}); err != nil {
		return nothing, err
	}
	return came, q.AddLine(ctx, db.AddLineParams{CallID: call, ThreadID: thread.ID})
}

// Tell implements slackapp.WordStore.
func (s *Words) Tell(ctx context.Context, n slackapp.Notice) error {
	err := db.New(s.pool).AddNotice(ctx, db.AddNoticeParams{TeamID: n.Workspace.Team, OrgGrn: n.Workspace.Org.String(),
		Channel: n.Channel, SlackUser: n.User, Thread: pgtype.Text{String: n.Thread, Valid: n.Thread != ""}, Says: string(n.Says),
		Every: pgtype.Interval{Microseconds: slackapp.NoticeEvery.Microseconds(), Valid: true}})
	return classified(err, "keep a notice for somebody in slack")
}

// holdMessage holds the workspace, its channel and the channel's message of
// the time ts, and answers the channel and whether a bot was given it: a
// channel of no ID where garam knows none, or the workspace is connected no
// more.
func holdMessage(ctx context.Context, q *db.Queries, w slackapp.Workspace, channel, ts string) (db.HoldNamedChannelRow, error) {
	if _, err := q.HoldWorkspace(ctx, db.HoldWorkspaceParams{TeamID: w.Team, OrgGrn: w.Org.String()}); err != nil {
		return db.HoldNamedChannelRow{}, ignored(err)
	}
	held, err := q.HoldNamedChannel(ctx, db.HoldNamedChannelParams{TeamID: w.Team, Channel: channel})
	if err != nil {
		return db.HoldNamedChannelRow{}, ignored(err)
	}
	return held, q.LockMessage(ctx, db.LockMessageParams{ChannelID: held.ID, Ts: ts})
}

// ignored is err, or nil where it is only that there is no such row.
func ignored(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// calleeOf answers the bot of the channel that h calls, or false.
func calleeOf(ctx context.Context, q *db.Queries, channel pgtype.UUID, was string, h slackapp.Heard) (string, bool, error) {
	rows, err := q.ListBotsOfChannels(ctx, []pgtype.UUID{channel})
	if err != nil {
		return "", false, err
	}
	bots, err := channelBots(rows)
	if err != nil {
		return "", false, err
	}
	var last grn.GRN
	if was != "" {
		if last, err = grn.Parse(was); err != nil {
			return "", false, err
		}
	}
	bot, called := h.Callee(bots, last)
	return bot.String(), called, nil
}

// PassBy implements slackapp.WordStore.
func (s *Words) PassBy(ctx context.Context, w slackapp.Workspace, eventID, channel, thread string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		n, err := q.CountNotGiven(ctx, db.CountNotGivenParams{TeamID: w.Team, Channel: channel, Thread: thread})
		if err != nil || n == 0 {
			return err
		}
		if taken, err := take(ctx, q, eventID); err != nil || taken {
			return err
		}
		return errTaken
	})
	if errors.Is(err, errTaken) {
		return nil
	}
	return pgxerr.Classify(err, "count a message of slack", nil, nil)
}

// errTaken gives up a transaction of an event that was taken before.
var errTaken = errors.New("the event was taken before")

// Gone implements slackapp.WordStore. It asks nothing of the channel's bots:
// words are kept after the last of them was taken out.
func (s *Words) Gone(ctx context.Context, w slackapp.Workspace, channel, ts string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		held, err := holdMessage(ctx, q, w, channel, ts)
		if err != nil || !held.ID.Valid {
			return err
		}
		if err := q.MarkGone(ctx, db.MarkGoneParams{ChannelID: held.ID, Ts: ts}); err != nil {
			return err
		}
		return q.DeleteWords(ctx, db.DeleteWordsParams{ChannelID: held.ID, Ts: ts})
	})
	return pgxerr.Classify(err, "delete what was written in slack", nil, nil)
}

// SweepWords implements slackapp.WordStore. One step that fails leaves the
// others their turn.
func (s *Words) SweepWords(ctx context.Context, now time.Time) error {
	q := db.New(s.pool)
	var failed []error
	for {
		n, err := q.DeleteOldWords(ctx, db.DeleteOldWordsParams{Now: stamp(now), ReadBefore: stamp(now.Add(-slackapp.WordsKeptRead)), Max: wordsBatch})
		if err != nil {
			failed = append(failed, err)
		}
		if err != nil || n < wordsBatch {
			break
		}
	}
	words, calls := stamp(now.Add(-slackapp.WordsKept)), stamp(now.Add(-slackapp.CallsKept))
	failed = append(failed, q.DeleteOldGone(ctx, words), q.DeleteOldAnswers(ctx, words), q.DeleteOldCalls(ctx, calls), q.DeleteOldThreads(ctx, calls))
	return pgxerr.Classify(errors.Join(failed...), "delete what slack said", nil, nil)
}
