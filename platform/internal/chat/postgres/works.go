package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// KeySpace runs a function in one transaction with the keys of the
// conversations, and of nothing else. The function runs again where a
// key had to be fetched first.
type KeySpace interface {
	WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
}

// Works keeps the works of chat turns, their words sealed under the
// organization's space key.
type Works struct {
	keys KeySpace
	log  *slog.Logger
	// warned is when each organization's unopened words were last said.
	mu     sync.Mutex
	warned map[string]time.Time
}

// unopenedSaidEvery is how often one organization's unopened words are
// said: a stream reads many times a second while a key is away.
const unopenedSaidEvery = 10 * time.Minute

func (w *Works) warnUnopened(ctx context.Context, org grn.GRN, attrs ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at, ok := w.warned[org.String()]; ok && time.Since(at) < unopenedSaidEvery {
		return
	}
	if w.warned == nil {
		w.warned = map[string]time.Time{}
	}
	w.warned[org.String()] = time.Now()
	w.log.WarnContext(ctx, "words of a chat work could not be opened", attrs...)
}

var _ chat.Works = (*Works)(nil)

// NewWorks constructs the store of the works.
func NewWorks(keys KeySpace, log *slog.Logger) *Works { return &Works{keys: keys, log: log} }

// ReportWork implements chat.Works. Where the organization's key cannot
// be had, what the report says without a word is kept and its words are
// dropped. A step holding output under an older key that cannot be had
// keeps its words and output as they stand.
func (w *Works) ReportWork(ctx context.Context, bot grn.GRN, turn string, r chat.WorkReport) (chat.TurnState, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return chat.TurnState{}, chat.ErrNoTurn
	}
	// A claim that is none matches no turn's.
	claim, claimErr := uuid.Parse(r.Claim)
	r = r.Sized()
	var unsealed, stuck error
	var state chat.TurnState
	err = w.keys.WithPages(ctx, "report chat work", func(t pgx.Tx, keys seal.PageKeys) error {
		unsealed, stuck, state = nil, nil, chat.TurnState{}
		q := db.New(t)
		turnID := pgtype.UUID{Bytes: id, Valid: true}
		row, err := q.LockWorkTurn(ctx, db.LockWorkTurnParams{ID: turnID, BotGrn: bot.String(), Grace: grace()})
		if errors.Is(err, pgx.ErrNoRows) {
			state.Gone, err = gone(ctx, q, bot, turnID)
			return err
		}
		if err != nil {
			return pgxerr.Classify(err, "read the turn of a work", nil, nil)
		}
		if claimErr != nil || !row.ClaimID.Valid || row.ClaimID.Bytes != claim {
			return chat.ErrStaleTurn
		}
		if row.StopLapsed {
			return chat.ErrStopped
		}
		state.Watched, state.Stop = row.Watched, row.Stopped
		// A turn that was acknowledged is over: nothing of its work is
		// changed, and no output's time begins again.
		if row.Completed {
			return nil
		}
		if r.Name == nil && r.Progress == nil && r.NewsAt == nil && r.Failed == nil && len(r.Steps) == 0 {
			return nil
		}
		s := sealing{q: q, keys: keys, owner: seal.Owner{GRN: row.OrgGrn}, conversation: uuidString(row.Conversation)}
		s.page, unsealed = s.writing(ctx)
		err = s.keep(ctx, turnID, row.ClaimID, r)
		stuck = s.stuck
		return err
	})
	if err == nil && unsealed != nil {
		// The error says why there is no key, and no word of the report.
		w.log.WarnContext(ctx, "a chat work's words were dropped: the space key cannot be had",
			"turn", id.String(), "error", unsealed)
	}
	if err == nil && stuck != nil {
		w.log.WarnContext(ctx, "a chat work's step kept its words and output: an older space key cannot be had",
			"turn", id.String(), "error", stuck)
	}
	if err != nil {
		return chat.TurnState{}, err
	}
	return state, nil
}

// TurnState implements chat.Works.
func (w *Works) TurnState(ctx context.Context, bot grn.GRN, turn, claim string) (chat.TurnState, time.Duration, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return chat.TurnState{}, 0, chat.ErrNoTurn
	}
	held, claimErr := uuid.Parse(claim)
	var state chat.TurnState
	var watchedFor time.Duration
	err = w.keys.WithPages(ctx, "read a chat turn's state", func(t pgx.Tx, _ seal.PageKeys) error {
		state, watchedFor = chat.TurnState{}, 0
		q := db.New(t)
		turnID := pgtype.UUID{Bytes: id, Valid: true}
		row, err := q.ReadTurnState(ctx, db.ReadTurnStateParams{ID: turnID, BotGrn: bot.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			state.Gone, err = gone(ctx, q, bot, turnID)
			return err
		}
		if err != nil {
			return pgxerr.Classify(err, "read a chat turn's state", nil, nil)
		}
		if claimErr != nil || !row.ClaimID.Valid || row.ClaimID.Bytes != held {
			return chat.ErrStaleTurn
		}
		state.Watched, state.Stop = row.Watched, row.Stopped
		watchedFor = time.Duration(row.WatchedFor) * time.Microsecond
		return nil
	})
	if err != nil {
		return chat.TurnState{}, 0, err
	}
	return state, watchedFor, nil
}

// gone answers true for a turn of bot that was deleted, and ErrNoTurn
// for any other that is not there.
func gone(ctx context.Context, q *db.Queries, bot grn.GRN, turn pgtype.UUID) (bool, error) {
	ok, err := q.GoneTurn(ctx, db.GoneTurnParams{TurnID: turn, BotGrn: bot.String()})
	if err != nil {
		return false, pgxerr.Classify(err, "read a deleted turn", chat.ErrNoTurn, nil)
	}
	return ok, nil
}

func grace() pgtype.Interval {
	return pgtype.Interval{Microseconds: chat.StopGrace.Microseconds(), Valid: true}
}

// sealing keeps one report under the conversation's key.
type sealing struct {
	q            *db.Queries
	keys         seal.PageKeys
	owner        seal.Owner
	conversation string
	// page is the key writes seal under, nil where it cannot be had.
	page *seal.Page
	// stuck is why a step's words were left as they stood.
	stuck error
}

func (s *sealing) writing(ctx context.Context) (*seal.Page, error) {
	return s.keys.Write(ctx, s.owner, s.conversation)
}

// version is page's where a value of the row is sealed under it, and
// NULL where the row holds none.
func version(page *seal.Page, values ...[]byte) pgtype.Int4 {
	for _, v := range values {
		if v != nil {
			return pgtype.Int4{Int32: page.Version(), Valid: true}
		}
	}
	return pgtype.Int4{}
}

func (s *sealing) keep(ctx context.Context, turn, claim pgtype.UUID, r chat.WorkReport) error {
	if err := s.q.DeleteStaleWork(ctx, db.DeleteStaleWorkParams{TurnID: turn, ClaimID: claim}); err != nil {
		return pgxerr.Classify(err, "drop the work of an earlier hand-out", nil, nil)
	}
	if err := s.q.EnsureWork(ctx, db.EnsureWorkParams{TurnID: turn, ClaimID: claim}); err != nil {
		return pgxerr.Classify(err, "keep a chat work", nil, nil)
	}
	update := db.UpdateWorkParams{TurnID: turn}
	if r.Name != nil && s.page != nil {
		name, err := s.page.Seal(seal.Place{Column: chat.ColumnWorkName, Row: uuidString(turn)}, []byte(*r.Name))
		if err != nil {
			return err
		}
		update.Name, update.KeyVersion = name, version(s.page, name)
	}
	if r.Progress != nil {
		update.Done = pgtype.Int4{Int32: int32(r.Progress.Done), Valid: true}   //nolint:gosec // bounded by the route
		update.Total = pgtype.Int4{Int32: int32(r.Progress.Count), Valid: true} //nolint:gosec // bounded by the route
	}
	if r.NewsAt != nil {
		update.NewsAt = pgtype.Timestamptz{Time: *r.NewsAt, Valid: true}
	}
	if r.Failed != nil {
		update.Failed = pgtype.Bool{Bool: *r.Failed, Valid: true}
	}
	for _, step := range r.Steps {
		added, err := s.keepStep(ctx, turn, step)
		if err != nil {
			return err
		}
		if added {
			update.AddedSteps++
		}
	}
	if err := s.q.UpdateWork(ctx, update); err != nil {
		return pgxerr.Classify(err, "keep a chat work", nil, nil)
	}
	if err := s.q.DropStepsPast(ctx, db.DropStepsPastParams{TurnID: turn, Keep: chat.WorkSteps}); err != nil {
		return pgxerr.Classify(err, "drop the oldest steps", nil, nil)
	}
	if err := s.q.ForgetDroppedPast(ctx, db.ForgetDroppedPastParams{TurnID: turn, Keep: chat.WorkDroppedSteps}); err != nil {
		return pgxerr.Classify(err, "forget the oldest dropped steps", nil, nil)
	}
	if err := s.q.DropOutputPast(ctx, db.DropOutputPastParams{TurnID: turn, Keep: chat.WorkOutputBytes}); err != nil {
		return pgxerr.Classify(err, "drop the oldest output", nil, nil)
	}
	return nil
}

// keepStep keeps one step, and answers whether it is new.
func (s *sealing) keepStep(ctx context.Context, turn pgtype.UUID, step chat.Step) (bool, error) {
	kept, err := s.q.LockStep(ctx, db.LockStepParams{TurnID: turn, StepID: step.ID})
	added := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !added {
		return false, pgxerr.Classify(err, "read a step", nil, nil)
	}
	if kept.Dropped {
		return false, nil
	}
	// What an ended step printed does not change, so output removed from
	// one is not taken again: a report that repeats it would start its
	// OutputKept anew.
	if kept.EndedAt.Valid && kept.Output == nil && kept.CutBytes.Valid && !kept.CutAt.Valid {
		step.Output = nil
	}
	put := db.PutStepParams{
		TurnID: turn, StepID: step.ID, State: string(step.State), Withheld: step.Withheld,
		ParentID:  pgtype.Text{String: step.Parent, Valid: step.Parent != ""},
		StartedAt: pgtype.Timestamptz{Time: step.StartedAt, Valid: true},
		Words:     kept.Words,
		Output:    kept.Output, OutputSize: kept.OutputSize, OutputAt: kept.OutputAt,
		CutAt: kept.CutAt, CutBytes: kept.CutBytes, KeyVersion: kept.KeyVersion,
	}
	if step.EndedAt != nil {
		put.EndedAt = pgtype.Timestamptz{Time: *step.EndedAt, Valid: true}
	}
	if step.ExitCode != nil {
		put.ExitCode = pgtype.Int4{Int32: int32(*step.ExitCode), Valid: true} //nolint:gosec // an exit code
	}
	if step.Withheld {
		put.Output, put.OutputSize, put.OutputAt = nil, 0, pgtype.Timestamptz{}
		put.CutAt, put.CutBytes = pgtype.Int4{}, pgtype.Int8{}
	}
	if s.page != nil {
		if err := s.sealStep(&put, turn, step); err != nil {
			return false, err
		}
		if s.repeats(ctx, turn, step, kept) {
			put.OutputAt = kept.OutputAt
		}
		movable, err := s.moveOutput(ctx, &put, turn, step, kept)
		if err != nil {
			return false, err
		}
		if movable {
			put.KeyVersion = version(s.page, put.Words, put.Output)
		} else {
			// The row has one version, which stays the output's.
			put.Words = kept.Words
		}
	} else if put.Words == nil && put.Output == nil {
		put.KeyVersion = pgtype.Int4{}
	}
	if err := s.q.PutStep(ctx, put); err != nil {
		return false, pgxerr.Classify(err, "keep a step", nil, nil)
	}
	return added, nil
}

// place is where a value of the step stands. A step's id names it within
// its work, so the turn's stands before it.
func place(column string, turn pgtype.UUID, step string) seal.Place {
	return seal.Place{Column: column, Row: uuidString(turn) + "/" + step}
}

// sealStep seals what the report says of the step into put.
func (s *sealing) sealStep(put *db.PutStepParams, turn pgtype.UUID, step chat.Step) error {
	words, err := json.Marshal(step.Words)
	if err != nil {
		return errorx.Wrap(err, "chat: encode a step's words", errorx.KindInternal)
	}
	if put.Words, err = s.page.Seal(place(chat.ColumnStepWords, turn, step.ID), words); err != nil {
		return err
	}
	if step.Output == nil || step.Withheld {
		return nil
	}
	if put.Output, err = s.page.Seal(place(chat.ColumnStepOutput, turn, step.ID), []byte(*step.Output)); err != nil {
		return err
	}
	put.OutputSize = int32(len(*step.Output)) //nolint:gosec // cut to StepOutputBytes
	put.OutputAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
	put.CutAt, put.CutBytes = pgtype.Int4{}, pgtype.Int8{}
	if step.Cut != nil {
		put.CutAt = pgtype.Int4{Int32: int32(step.Cut.At), Valid: true} //nolint:gosec // within the output
		put.CutBytes = pgtype.Int8{Int64: step.Cut.Bytes, Valid: true}
	}
	return nil
}

// repeats says whether the report names the output the step already
// keeps, which stays as old as it was. One whose kept output cannot be
// opened is not known to.
func (s *sealing) repeats(ctx context.Context, turn pgtype.UUID, step chat.Step, kept db.LockStepRow) bool {
	if step.Output == nil || step.Withheld || kept.Output == nil {
		return false
	}
	page, err := s.reading(ctx, kept.KeyVersion.Int32)
	if err != nil {
		return false
	}
	plain, err := page.Open(place(chat.ColumnStepOutput, turn, step.ID), kept.Output)
	return err == nil && string(plain) == *step.Output
}

// moveOutput seals the output a report did not name again, where it
// stands under another version of the key than the row's words now do.
// It answers false where that older key cannot be had, for whatever
// reason, and put is left as it was: the key may come back. Output that
// its key does not open is dropped, and what it held in bytes stays.
func (s *sealing) moveOutput(ctx context.Context, put *db.PutStepParams, turn pgtype.UUID, step chat.Step, kept db.LockStepRow) (bool, error) {
	if step.Output != nil || step.Withheld || kept.Output == nil || kept.KeyVersion.Int32 == s.page.Version() {
		return true, nil
	}
	old, err := s.reading(ctx, kept.KeyVersion.Int32)
	if err != nil {
		s.stuck = err
		return false, nil
	}
	at := place(chat.ColumnStepOutput, turn, step.ID)
	plain, err := old.Open(at, kept.Output)
	if err != nil {
		if !put.CutBytes.Valid {
			put.CutBytes = pgtype.Int8{Int64: int64(put.OutputSize), Valid: true}
		}
		put.Output, put.OutputSize, put.OutputAt, put.CutAt = nil, 0, pgtype.Timestamptz{}, pgtype.Int4{}
		return true, nil
	}
	put.Output, err = s.page.Seal(at, plain)
	return true, err
}

func (s *sealing) reading(ctx context.Context, v int32) (*seal.Page, error) {
	return s.keys.Version(ctx, s.owner, v, s.conversation)
}

// Work implements chat.Works. A word whose key cannot be had is answered
// empty.
func (w *Works) Work(ctx context.Context, org, person grn.GRN, turn string) (chat.Work, error) {
	id, err := uuid.Parse(turn)
	if err != nil {
		return chat.Work{}, chat.ErrNoTurn
	}
	var (
		out     chat.Work
		unread  error
		turnID  = pgtype.UUID{Bytes: id, Valid: true}
		missing = 0
	)
	err = w.keys.WithPages(ctx, "read chat work", func(t pgx.Tx, keys seal.PageKeys) error {
		unread, missing = nil, 0
		q := db.New(t)
		row, err := q.ReadWork(ctx, db.ReadWorkParams{ID: turnID, OrgGrn: org.String(), PersonGrn: person.String()})
		if err != nil {
			return pgxerr.Classify(err, "read a chat work", chat.ErrNoTurn, nil)
		}
		steps, err := q.ReadSteps(ctx, turnID)
		if err != nil {
			return pgxerr.Classify(err, "read a work's steps", nil, nil)
		}
		s := sealing{q: q, keys: keys, owner: seal.Owner{GRN: org.String()}, conversation: uuidString(row.Conversation)}
		open := s.opening(ctx, &unread, &missing)
		out = chat.Work{
			Name:      string(open(row.KeyVersion, seal.Place{Column: chat.ColumnWorkName, Row: id.String()}, row.Name)),
			StartedAt: row.StartedAt.Time, EndedAt: timeOf(row.CompletedAt), NewsAt: timeOf(row.NewsAt),
			Failed: row.Failed, StepCount: int(row.StepCount),
		}
		if row.Done.Valid && row.Total.Valid {
			out.Progress = &chat.Progress{Done: int(row.Done.Int32), Count: int(row.Total.Int32)}
		}
		out.Steps, err = readSteps(turnID, steps, nil, open)
		return err
	})
	if err != nil {
		return chat.Work{}, err
	}
	if unread != nil {
		w.warnUnopened(ctx, org, "turn", id.String(), "values", missing, "error", unread)
	}
	return out, nil
}

// opener opens a sealed value of a work, and answers nothing for one
// that does not open.
type opener func(version pgtype.Int4, at seal.Place, sealed []byte) []byte

// opening is an opener that keeps each version's key, and counts in
// missing what it could not open, with the last reason in unread.
func (s *sealing) opening(ctx context.Context, unread *error, missing *int) opener {
	pages := map[int32]*seal.Page{}
	return func(v pgtype.Int4, at seal.Place, sealed []byte) []byte {
		if sealed == nil {
			return nil
		}
		page := pages[v.Int32]
		if page == nil {
			var err error
			if page, err = s.reading(ctx, v.Int32); err != nil {
				*unread, *missing = err, *missing+1
				return nil
			}
			pages[v.Int32] = page
		}
		plain, err := page.Open(at, sealed)
		if err != nil {
			*unread, *missing = err, *missing+1
			return nil
		}
		// Nil says that a value did not open, so an empty one is not.
		if plain == nil {
			plain = []byte{}
		}
		return plain
	}
}

// readSteps opens the rows of a work's steps, of those only names where
// it is not nil.
func readSteps(turnID pgtype.UUID, rows []db.ReadStepsRow, only map[string]bool, open opener) ([]chat.Step, error) {
	var out []chat.Step
	for _, r := range rows {
		if only != nil && !only[r.StepID] {
			continue
		}
		step := chat.Step{
			ID: r.StepID, Parent: r.ParentID.String, State: chat.StepState(r.State),
			StartedAt: r.StartedAt.Time, EndedAt: timeOf(r.EndedAt), Withheld: r.Withheld,
		}
		words := open(r.KeyVersion, place(chat.ColumnStepWords, turnID, r.StepID), r.Words)
		if len(words) > 0 {
			if err := json.Unmarshal(words, &step.Words); err != nil {
				return nil, errorx.Wrap(err, "chat: decode a step's words", errorx.KindDataLoss)
			}
		}
		output := open(r.KeyVersion, place(chat.ColumnStepOutput, turnID, r.StepID), r.Output)
		if len(output) > 0 {
			text := string(output)
			step.Output = &text
		}
		step.Unopened = r.Words != nil && words == nil || r.Output != nil && output == nil
		if r.CutBytes.Valid {
			step.Cut = &chat.OutputCut{At: int(r.CutAt.Int32), Bytes: r.CutBytes.Int64}
		}
		if r.ExitCode.Valid {
			code := int(r.ExitCode.Int32)
			step.ExitCode = &code
		}
		out = append(out, step)
	}
	return out, nil
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// ForgetOutputs implements chat.Outputs.
func (s *Store) ForgetOutputs(ctx context.Context) error {
	kept := pgtype.Interval{Microseconds: chat.OutputKept.Microseconds(), Valid: true}
	for {
		n, err := s.q.ForgetStepOutputs(ctx, db.ForgetStepOutputsParams{Kept: kept, Batch: chat.OutputForgetBatch})
		if err != nil {
			return pgxerr.Classify(err, "remove old step output", nil, nil)
		}
		if n < chat.OutputForgetBatch {
			return nil
		}
	}
}

// ForgetGoneTurns implements chat.Outputs.
func (s *Store) ForgetGoneTurns(ctx context.Context) error {
	kept := pgtype.Interval{Microseconds: chat.GoneKept.Microseconds(), Valid: true}
	if err := s.q.ForgetGoneTurns(ctx, kept); err != nil {
		return pgxerr.Classify(err, "forget old deleted turns", nil, nil)
	}
	return nil
}

var _ chat.Outputs = (*Store)(nil)
