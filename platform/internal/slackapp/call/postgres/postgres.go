// Package postgres keeps the work of the calls from Slack: what starts the
// bots on them, what they answered, and garam's own lines.
package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/call"
	"github.com/garamsh/garam-server/platform/internal/slackapp/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Work starts the clusters' bots on the calls from Slack, and takes what
// they answer (ADR-0478 decisions 8 and 10).
type Work struct {
	pool  *pgxpool.Pool
	keys  sealedtext.KeySpace
	holds botrunpg.Holds
}

var (
	_ call.AnswerStore = (*Work)(nil)
	_ call.LineStore   = (*Work)(nil)
)

// New answers the work of the calls, whose bots holds holds.
func New(pool *pgxpool.Pool, keys sealedtext.KeySpace, holds botrunpg.Holds) *Work {
	return &Work{pool: pool, keys: keys, holds: holds}
}

// waitingMost is how many calls of a bot one look reads.
const waitingMost = 50

// Waiting answers the calls that wait for bot, the oldest first, each work
// of its own that who called asked for. It closes those that may start
// nothing any more.
func (s *Work) Waiting(ctx context.Context, org, bot grn.GRN) ([]botrun.Candidate, error) {
	const op = "read the slack calls that wait for a bot"
	var out []botrun.Candidate
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, _ seal.Keys) error {
		q := db.New(tx)
		rows, err := q.WaitingCalls(ctx, db.WaitingCallsParams{OrgGrn: org.String(), BotGrn: bot.String(), Most: waitingMost})
		if err != nil {
			return err
		}
		out = nil
		closed := map[call.Closed][]pgtype.UUID{}
		for _, r := range rows {
			if why := closedBy(r); why != "" {
				closed[why] = append(closed[why], r.ID)
				continue
			}
			out = append(out, candidate(r))
		}
		for why, ids := range closed {
			if err := q.CloseCalls(ctx, db.CloseCallsParams{Ids: ids, Why: string(why)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, classified(err, op)
	}
	return out, nil
}

// candidate is the work of a call that waits. Each is a run of its own.
func candidate(r db.WaitingCallsRow) botrun.Candidate {
	return botrun.Candidate{Rows: []string{uuid.UUID(r.ID.Bytes).String()}, Askers: []string{r.UserGrn}}
}

// closedBy is why a call that waits may start nothing any more, empty where
// it may.
func closedBy(r db.WaitingCallsRow) call.Closed {
	switch {
	case r.Over:
		return call.ClosedAside
	case r.Lost:
		return call.ClosedChannel
	}
	return ""
}

// Refuse closes rows whose caller may not give the bot work. What they
// called for is not tried again, and their thread says so.
func (s *Work) Refuse(ctx context.Context, rows []string) error {
	const op = "refuse a slack call"
	ids, err := rowIDs(rows)
	if err != nil {
		return err
	}
	return classified(s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, _ seal.Keys) error {
		return db.New(tx).CloseCalls(ctx, db.CloseCallsParams{Ids: ids, Why: string(call.ClosedCaller)})
	}), op)
}

func rowIDs(rows []string) ([]pgtype.UUID, error) {
	out := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		id, err := uuid.Parse(row)
		if err != nil {
			return nil, botrun.ErrNotFound
		}
		out[i] = uid(id)
	}
	return out, nil
}

// Start begins the run of the call c for bot, in the conversation the bot
// had with that caller in the thread, where all it was given of it is kept.
// It is botrun.ErrState where c no longer stands as it was read or a switch
// holds the bot, and botrun.ErrTooMany past a limit of l.
func (s *Work) Start(ctx context.Context, org, bot grn.GRN, c botrun.Candidate, l botrun.Limits) error {
	const op = "start a bot on a slack call"
	ids, err := rowIDs(c.Rows)
	if err != nil {
		return err
	}
	if len(ids) != 1 {
		return botrun.ErrState
	}
	return classified(s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		q := db.New(tx)
		// The switches are asked first, as for a task.
		if held, err := s.holds(ctx, tx, keys, org, bot); err != nil {
			return err
		} else if held {
			return botrun.ErrState
		}
		called, err := q.HoldWaitingCall(ctx, db.HoldWaitingCallParams{ID: ids[0], BotGrn: bot.String(), OrgGrn: org.String()})
		if err != nil {
			return stale(err)
		}
		if _, err := q.HoldWords(ctx, called); err != nil {
			return stale(err)
		}
		rows, err := q.WaitingCalls(ctx, db.WaitingCallsParams{OrgGrn: org.String(), BotGrn: bot.String(), RowID: ids[0], Most: 1})
		if err != nil {
			return err
		}
		if len(rows) != 1 || closedBy(rows[0]) != "" {
			return botrun.ErrState
		}
		conversation, err := conversationIn(ctx, q, rows[0].ThreadID, bot, c.Askers)
		if err != nil {
			return err
		}
		// One that is started again has no line any more.
		if err := q.AddLine(ctx, db.AddLineParams{CallID: called, ThreadID: rows[0].ThreadID}); err != nil {
			return err
		}
		return botrunpg.BeginGiven(ctx, tx, botrunpg.Given{Kind: botrun.KindSlack, Org: org.String(), Bot: bot,
			Conversation: conversation, Rows: []uuid.UUID{ids[0].Bytes}, Askers: c.Askers}, l)
	}), op)
}

// stale is botrun.ErrState where err is that there is no such row.
func stale(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return botrun.ErrState
	}
	return err
}

// conversationIn is the name of the one that a run askers ask for goes on
// in: the bot's latest in the thread where it may, and else a new one.
func conversationIn(ctx context.Context, q *db.Queries, thread pgtype.UUID, bot grn.GRN, askers []string) (string, error) {
	runs, err := q.HoldConversation(ctx, db.HoldConversationParams{ThreadID: thread, BotGrn: bot.String()})
	if err != nil {
		return "", err
	}
	name := ""
	for _, r := range runs {
		if !botrunpg.GoesOn(askers, r.Askers, r.Outside) {
			return uuid.NewString(), nil
		}
		name = r.Conversation
	}
	if name == "" {
		name = uuid.NewString()
	}
	return name, nil
}

// Give is botrunpg.Gives.
func Give(ctx context.Context, tx pgx.Tx, run uuid.UUID) (bool, error) {
	n, err := db.New(tx).GiveWords(ctx, uid(run))
	return n > 0, classified(err, "give a run the words of a slack call")
}

// Answer ends the turn of a call that bot answered with said, and keeps
// that, which the run ended by, to be posted. Nothing comes of the answer of
// one that was told to stop, nor of one that failed, which the call's line
// says. It is botrun.ErrNotFound for any other turn.
func (s *Work) Answer(ctx context.Context, bot grn.GRN, turn, claim, said string, failed bool) error {
	const op = "keep a bot's answer to a slack call"
	org := grn.Org(bot.Organization)
	return classified(s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		how := botrun.EndedDone
		if failed {
			how = botrun.EndedFailed
		}
		run, err := botrunpg.CompleteCall(ctx, tx, bot, turn, claim, how)
		if err != nil || run == uuid.Nil || failed {
			return err
		}
		q := db.New(tx)
		of, err := q.CallOfRun(ctx, uid(run))
		if err != nil {
			// The channel went meanwhile, and its lines with it.
			return ignored(err)
		}
		if strings.TrimSpace(said) == "" {
			return q.EndAnswer(ctx, db.EndAnswerParams{CallID: of.CallID, Answer: pgtype.Text{String: answerNone, Valid: true}})
		}
		if said, err = chat.Body(said); err != nil {
			return err
		}
		sealed, err := sealedtext.Seal(ctx, keys, answerAt(org.String(), of.CallID.Bytes), said)
		if err != nil {
			return err
		}
		return q.KeepAnswer(ctx, db.KeepAnswerParams{CallID: of.CallID, OrgGrn: org.String(), BotGrn: bot.String(), RunID: uid(run),
			ChannelID: of.ChannelID, Thread: of.Thread, Said: sealed.Sealed, KeyVersion: sealed.Version})
	}), op)
}

// What comes of a bot's last words that are no call of the connection.
const (
	answerNone    = "none"
	answerRefused = "refused"
)

// answerAt is where the sealed answer to a call stands.
func answerAt(org string, id uuid.UUID) sealedtext.Place {
	return sealedtext.Place{Org: org, ID: id, Column: call.ColumnAnswer, Row: id.String()}
}

// NextAnswer implements call.AnswerStore. The answer is left to who took it
// for as long as the turn is.
func (s *Work) NextAnswer(ctx context.Context, t call.Turn) (call.Said, bool, error) {
	const op = "read a bot's answer to a slack call"
	var out call.Said
	if mine, err := s.keepTurn(ctx, t); err != nil || !mine {
		return out, false, err
	}
	found := false
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		found = false
		row, err := db.New(tx).ClaimAnswer(ctx, db.ClaimAnswerParams{Lease: interval(call.TurnLease), OrgGrn: t.Org, Due: pgtype.Timestamptz{Time: t.At, Valid: true}})
		if err != nil {
			return ignored(err)
		}
		org, err := grn.Parse(row.OrgGrn)
		if err != nil {
			return err
		}
		bot, err := grn.Parse(row.BotGrn)
		if err != nil {
			return err
		}
		at := answerAt(row.OrgGrn, row.CallID.Bytes)
		said, err := sealedtext.Open(ctx, keys, sealedtext.Kept{Place: at,
			Text: sealedtext.Text{Sealed: row.Said, Version: row.KeyVersion}})
		if err != nil {
			return err
		}
		found = true
		out = call.Said{Call: row.CallID.Bytes, Org: org, Bot: bot, Run: row.RunID.Bytes, Connection: row.Connection,
			Channel: row.ChannelID.Bytes, Thread: row.Thread, Text: said[0].Text, At: row.SaidAt.Time}
		return nil
	})
	if err != nil {
		return call.Said{}, false, classified(err, op)
	}
	return out, found, nil
}

// EndAnswer implements call.AnswerStore.
func (s *Work) EndAnswer(ctx context.Context, a call.Said, refused bool) error {
	const op = "end a bot's answer to a slack call"
	return classified(s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, _ seal.Keys) error {
		q := db.New(tx)
		if err := q.EndAnswer(ctx, db.EndAnswerParams{CallID: uid(a.Call), Answer: pgtype.Text{String: answerRefused, Valid: refused}}); err != nil {
			return err
		}
		return q.DropAnswer(ctx, db.DropAnswerParams{CallID: uid(a.Call), RunID: uid(a.Run)})
	}), op)
}

// Listed answers the calls of bot that l asks for, the newest first, and how
// many of those l is told of are unread.
func (s *Work) Listed(ctx context.Context, org, bot grn.GRN, l call.Listing) ([]call.Call, int, error) {
	const op = "list the slack calls of a bot"
	var run pgtype.UUID
	if l.Run != "" {
		id, err := uuid.Parse(l.Run)
		if err != nil {
			return nil, 0, botrun.ErrNotFound
		}
		run = uid(id)
	}
	ask := db.ListCallsParams{BotGrn: bot.String(), OrgGrn: org.String(), RunID: run, Done: l.Done, Unread: l.Unread,
		Link: l.Link, Most: int32(l.Max), PerLink: int64(l.PerLink)}
	if l.Started != nil {
		ask.Started = pgtype.Bool{Bool: *l.Started, Valid: true}
	}
	if !l.After.IsZero() {
		ask.AfterAt, ask.AfterID = pgtype.Timestamptz{Time: l.After, Valid: true}, uid(l.AfterRow)
	}
	var out []call.Call
	var unread int64
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		q := db.New(tx)
		rows, err := q.ListCalls(ctx, ask)
		if err != nil {
			return err
		}
		if unread, err = q.CountUnreadCalls(ctx, db.CountUnreadCallsParams{BotGrn: ask.BotGrn, OrgGrn: ask.OrgGrn, RunID: run}); err != nil {
			return err
		}
		out = make([]call.Call, len(rows))
		for i, r := range rows {
			if out[i], err = listed(r); err != nil {
				return err
			}
		}
		return fill(ctx, q, keys, out, l)
	})
	return out, int(unread), classified(err, op)
}

func listed(r db.ListCallsRow) (call.Call, error) {
	out := call.Call{ID: r.ID.Bytes, Row: r.RowID.Bytes, Link: r.Link, Channel: r.ChannelID.Bytes, At: r.At.Time,
		Read: r.ReadAt.Valid, Done: r.DoneAt.Valid, Started: r.Started, NotGiven: int(r.NotGiven)}
	if r.Later.Valid {
		out.Later = &r.Later.Time
	}
	var err error
	if out.Caller, err = grn.Parse(r.UserGrn); err != nil {
		return out, err
	}
	if r.TeamID.Valid {
		out.Workspace, err = workspaceOf(r.TeamID.String, r.OrgGrn.String, r.Name.String, r.BotUser.String, r.InstalledAt)
	}
	return out, err
}

// fill puts into the calls that l is told whole what was said in them.
func fill(ctx context.Context, q *db.Queries, keys seal.Keys, calls []call.Call, l call.Listing) error {
	at := map[uuid.UUID]*call.Call{}
	var whole []pgtype.UUID
	for i := range calls {
		if !l.Whole(calls[i]) {
			calls[i].NotGiven = 0
			continue
		}
		at[calls[i].ID] = &calls[i]
		whole = append(whole, uid(calls[i].ID))
	}
	if len(whole) == 0 {
		return nil
	}
	rows, err := q.WordsOfCalls(ctx, whole)
	if err != nil {
		return err
	}
	kept := make([]sealedtext.Kept, len(rows))
	for i, r := range rows {
		id := uuid.UUID(r.ID.Bytes)
		kept[i] = sealedtext.Kept{Place: sealedtext.Place{Org: r.OrgGrn, ID: id, Column: slackapp.ColumnSaid, Row: id.String()},
			Text: sealedtext.Text{Sealed: r.Said, Version: r.KeyVersion}}
	}
	said, err := sealedtext.Open(ctx, keys, kept...)
	if err != nil {
		return err
	}
	for i, r := range rows {
		if said[i].Unreadable {
			if l.Run != "" {
				return sealedtext.ErrUnreadable
			}
			continue
		}
		who, err := grn.Parse(r.UserGrn)
		if err != nil {
			return err
		}
		c := at[r.OfCall.Bytes]
		c.Messages = append(c.Messages, call.Message{Who: who, Text: said[i].Text, At: r.WrittenAt.Time,
			Asks: r.CallID == r.OfCall, LeftOut: r.LeftOut})
	}
	return nil
}

// ChannelsOf answers in which channel, by garam's ID, each of the runs of org
// that a call from Slack is of was called, zero where that is known no more.
func (s *Work) ChannelsOf(ctx context.Context, org grn.GRN, runs []string) (map[string]uuid.UUID, error) {
	const op = "read the slack channels of runs"
	ids, err := rowIDs(runs)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(s.pool).ChannelsOfRuns(ctx, db.ChannelsOfRunsParams{Runs: ids, OrgGrn: org.String()})
	if err != nil {
		return nil, classified(err, op)
	}
	out := make(map[string]uuid.UUID, len(rows))
	for _, r := range rows {
		out[uuid.UUID(r.RunID.Bytes).String()] = r.ChannelID.Bytes
	}
	return out, nil
}

// Turn implements call.Turns.
func (s *Work) Turn(ctx context.Context, sort call.Sort) (call.Turn, bool, error) {
	const op = "take the turn to write in slack"
	out, q := call.Turn{Sort: sort, Holder: uuid.New()}, db.New(s.pool)
	var at pgtype.Timestamptz
	var err error
	switch sort {
	case call.SortLines:
		var row db.TakeLineTurnRow
		row, err = q.TakeLineTurn(ctx, db.TakeLineTurnParams{Holder: uid(out.Holder), Lease: interval(call.TurnLease)})
		out.Org, at = row.OrgGrn, row.At
	case call.SortAnswers:
		var row db.TakeAnswerTurnRow
		row, err = q.TakeAnswerTurn(ctx, db.TakeAnswerTurnParams{Holder: uid(out.Holder), Lease: interval(call.TurnLease)})
		out.Org, at = row.OrgGrn, row.At
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return call.Turn{}, false, nil
	}
	out.At = at.Time
	return out, err == nil, classified(err, op)
}

// keepTurn keeps t for another lease, and is false where it is another's.
func (s *Work) keepTurn(ctx context.Context, t call.Turn) (bool, error) {
	n, err := db.New(s.pool).KeepTurn(ctx, db.KeepTurnParams{OrgGrn: t.Org, Sort: string(t.Sort), Holder: uid(t.Holder),
		Lease: interval(call.TurnLease)})
	return n == 1, classified(err, "keep the turn to write in slack")
}

// EndTurn implements call.Turns.
func (s *Work) EndTurn(ctx context.Context, t call.Turn) error {
	return classified(db.New(s.pool).EndTurn(ctx, db.EndTurnParams{OrgGrn: t.Org, Sort: string(t.Sort), Holder: uid(t.Holder)}),
		"end the turn to write in slack")
}

// noticesMost is how many notices one look takes.
const noticesMost = 50

// NextLine implements call.LineStore.
func (s *Work) NextLine(ctx context.Context, t call.Turn) (call.Line, bool, error) {
	const op = "read garam's line in slack"
	if mine, err := s.keepTurn(ctx, t); err != nil || !mine {
		return call.Line{}, false, err
	}
	r, err := db.New(s.pool).ClaimLine(ctx, db.ClaimLineParams{Lease: interval(call.LineLease), OrgGrn: t.Org, Due: pgtype.Timestamptz{Time: t.At, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return call.Line{}, false, nil
	}
	if err != nil {
		return call.Line{}, false, classified(err, op)
	}
	w, err := workspaceOf(r.TeamID, r.OrgGrn, r.Name, r.BotUser, r.InstalledAt)
	if err != nil {
		return call.Line{}, false, classified(err, op)
	}
	return call.Line{
		Call: r.CallID.Bytes, Workspace: w, Channel: slackapp.Channel{ID: r.ChannelID.Bytes, Slack: r.Channel}, Thread: r.Thread,
		Says: call.Saying(r.Says), TS: r.Ts, CalledAt: r.CalledAt.Time, Closed: call.Closed(r.Closed), Words: r.Words, Deleted: r.Deleted, Starts: int(r.Starts),
		Run: r.HasRun, Begun: r.Begun, Ended: botrun.Ending(r.Ended), Answering: r.Answering,
		Made: connection.CallState(r.Made), Over: r.MadeOver, Silent: r.Answer == answerNone, Withheld: r.Answer == answerRefused,
	}, true, nil
}

func workspaceOf(team, org, name, botUser string, installedAt pgtype.Timestamptz) (slackapp.Workspace, error) {
	of, err := grn.Parse(org)
	return slackapp.Workspace{Team: team, Org: of, Connection: name, BotUser: botUser, InstalledAt: installedAt.Time}, err
}

// KeepLine implements call.LineStore.
func (s *Work) KeepLine(ctx context.Context, id uuid.UUID, says call.Saying, ts string, after time.Duration) error {
	return classified(db.New(s.pool).KeepLine(ctx, db.KeepLineParams{CallID: uid(id), Says: string(says),
		Ts: pgtype.Text{String: ts, Valid: ts != ""}, After: interval(after)}), "keep garam's line in slack")
}

// EndLine implements call.LineStore.
func (s *Work) EndLine(ctx context.Context, l call.Line) error {
	return classified(db.New(s.pool).EndLine(ctx, db.EndLineParams{CallID: uid(l.Call), Starts: int32(l.Starts)}), "end garam's line in slack")
}

// Notices implements call.LineStore.
func (s *Work) Notices(ctx context.Context) ([]slackapp.Notice, error) {
	const op = "read garam's notices in slack"
	q := db.New(s.pool)
	rows, err := q.TakeNotices(ctx, noticesMost)
	if err != nil {
		return nil, classified(err, op)
	}
	out := make([]slackapp.Notice, len(rows))
	for i, r := range rows {
		w, err := workspaceOf(r.TeamID, r.OrgGrn, r.Name, r.BotUser, r.InstalledAt)
		if err != nil {
			return nil, classified(err, op)
		}
		out[i] = slackapp.Notice{Workspace: w, Channel: r.Channel, User: r.SlackUser, Thread: r.Thread, Says: slackapp.NoticeSays(r.Says)}
	}
	return out, classified(q.ForgetNotices(ctx, interval(slackapp.NoticeEvery)), op)
}

// NoticeBots implements call.LineStore.
func (s *Work) NoticeBots(ctx context.Context, w slackapp.Workspace, channel string) ([]string, error) {
	names, err := db.New(s.pool).ListCallable(ctx, db.ListCallableParams{TeamID: w.Team, Channel: channel})
	return names, classified(err, "read the bots that can be called in a slack channel")
}

// ignored is err, or nil where it is only that there is no such row.
func ignored(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// classified is err as this package answers it: one that is classified
// already is left as it is.
func classified(err error, op string) error {
	if err == nil || errorx.KindOf(err) != errorx.KindUnknown {
		return err
	}
	return pgxerr.Classify(err, op, nil, nil)
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}
