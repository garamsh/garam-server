package integration_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// workWorld is an organization with a bot on a cluster and a turn of it
// handed out.
type workWorld struct {
	registrationWorld
	t     *testing.T
	chats *chatpg.Store
	docs  *documentpg.Store
	works *chatpg.Works
	bot   grn.GRN
	turn  chat.Turn
	log   *lockedBuffer
}

func newWorkWorld(t *testing.T, name string) workWorld {
	t.Helper()
	w := workWorld{registrationWorld: newRegistrationWorld(t, name), t: t, log: &lockedBuffer{}}
	w.chats = chatpg.New(w.pool, keySpace(t, w.pool))
	w.docs = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.works = chatpg.NewWorks(w.docs.Scoped(seal.Conversations), slog.New(slog.NewJSONHandler(w.log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	w.bot = placeClusterBot(t, w.registrationWorld, "decl-"+name)
	w.turn = w.ask()
	return w
}

// ask has the person post to the bot, and hands the turn out to it.
func (w workWorld) ask() chat.Turn {
	w.t.Helper()
	ctx := context.Background()
	_, err := w.chats.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: w.bot.String(), Body: "ping"})
	require.NoError(w.t, err)
	turn, err := chat.PollTurn(ctx, w.chats, w.bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(w.t, err)
	return turn
}

// reported is what a report answered beside the turn's state.
func reported(_ chat.TurnState, err error) error { return err }

// report is a report of one step that says secret in every word.
func (w workWorld) report() chat.WorkReport {
	name, output, news := secret+" name", secret+" output", time.Now().UTC().Truncate(time.Millisecond)
	return chat.WorkReport{
		Claim: w.turn.Cursor, Name: &name, NewsAt: &news, Progress: &chat.Progress{Done: 1, Count: 3},
		Steps: []chat.Step{{
			ID: "s1", State: chat.StepRunning, StartedAt: news, Output: &output,
			Words: chat.StepWords{
				Kind: "command", Name: secret + " tool", Tool: secret + " server", Label: secret + " label",
				Title: secret + " title", Subject: secret + " subject", Command: secret + " command",
			},
		}},
	}
}

func (w workWorld) tell(r chat.WorkReport) {
	w.t.Helper()
	require.NoError(w.t, reported(w.works.ReportWork(context.Background(), w.bot, w.turn.ID, r)))
}

func (w workWorld) read() chat.Work {
	w.t.Helper()
	work, err := w.works.Work(context.Background(), w.org, w.owner, w.turn.ID)
	require.NoError(w.t, err)
	return work
}

func TestChatWork_IsStoredSealedAndReadsBackAsReported(t *testing.T) {
	w := newWorkWorld(t, "workseal")
	r := w.report()
	w.tell(r)

	work := w.read()
	assert.Equal(t, *r.Name, work.Name)
	assert.Equal(t, r.Progress, work.Progress)
	assert.Equal(t, 1, work.StepCount)
	require.Len(t, work.Steps, 1)
	assert.Equal(t, r.Steps[0].Words, work.Steps[0].Words)
	assert.Equal(t, r.Steps[0].Output, work.Steps[0].Output)
	assert.Empty(t, found(t, w.pool, secret+" "), "no table holds a word of it")

	execSQL(t, w.pool, `UPDATE bot_chat_works SET name = $1`, []byte(*r.Name))
	assert.Equal(t, []string{"bot_chat_works"}, holding(t, w.pool, hex.EncodeToString([]byte(*r.Name))),
		"the search finds a word written in plaintext")
}

// A step's later report that names no output leaves what is kept.
func TestChatWork_ALaterReportChangesWhatItNames(t *testing.T) {
	w := newWorkWorld(t, "workmerge")
	w.tell(w.report())
	ended := time.Now().UTC().Truncate(time.Millisecond)
	code := 2
	w.tell(chat.WorkReport{Claim: w.turn.Cursor, Steps: []chat.Step{{
		ID: "s1", State: chat.StepFailed, StartedAt: ended, EndedAt: &ended, ExitCode: &code,
		Words: chat.StepWords{Label: "ran"},
	}}})

	work := w.read()
	assert.Equal(t, secret+" name", work.Name)
	assert.Equal(t, 1, work.StepCount)
	require.Len(t, work.Steps, 1)
	assert.Equal(t, chat.StepFailed, work.Steps[0].State)
	assert.Equal(t, chat.StepWords{Label: "ran"}, work.Steps[0].Words)
	require.NotNil(t, work.Steps[0].Output)
	assert.Equal(t, secret+" output", *work.Steps[0].Output)

	w.tell(chat.WorkReport{Claim: w.turn.Cursor, Steps: []chat.Step{{ID: "s1", State: chat.StepFailed, StartedAt: ended, Withheld: true}}})
	assert.Nil(t, w.read().Steps[0].Output, "withheld output is not kept")
}

func TestChatWork_AValueMovedElsewhereDoesNotOpen(t *testing.T) {
	w := newWorkWorld(t, "workmoved")
	w.tell(w.report())
	other := w.report()
	other.Steps[0].ID = "s2"
	other.Steps[0].Words = chat.StepWords{Label: "other"}
	w.tell(other)
	require.Len(t, w.read().Steps, 2)
	require.Equal(t, secret+" label", w.read().Steps[0].Words.Label, "a value opens where it stands")

	for _, move := range []string{
		// Another row of the column.
		`UPDATE bot_chat_steps a SET words = b.words FROM bot_chat_steps b WHERE a.step_id = 's1' AND b.step_id = 's2' AND a.turn_id = b.turn_id`,
		// Another column of the row.
		`UPDATE bot_chat_steps SET words = output WHERE step_id = 's1'`,
	} {
		execSQL(t, w.pool, move)
		assert.Empty(t, w.read().Steps[0].Words, move)
	}

	w.tell(w.report())
	require.Equal(t, secret+" name", w.read().Name)
	execSQL(t, w.pool, `UPDATE bot_chat_contexts SET id = gen_random_uuid() WHERE org_grn = $1`, w.org.String())
	assert.Empty(t, w.read().Name, "another conversation's key does not open it")
}

func TestChatWork_AReportOfAnEarlierHandOutOrAnotherBotIsNotKept(t *testing.T) {
	w := newWorkWorld(t, "workclaim")
	ctx := context.Background()
	stale := w.report()
	stale.Claim = "00000000-0000-0000-0000-000000000000"
	require.ErrorIs(t, reported(w.works.ReportWork(ctx, w.bot, w.turn.ID, stale)), chat.ErrStaleTurn)
	require.ErrorIs(t, reported(w.works.ReportWork(ctx, grnOf("bot", "other"), w.turn.ID, w.report())), chat.ErrNoTurn)
	_, err := w.works.Work(ctx, w.org, w.owner, w.turn.ID)
	require.ErrorIs(t, err, chat.ErrNoTurn)

	w.tell(w.report())
	_, err = w.works.Work(ctx, grnOf("org", "other"), w.owner, w.turn.ID)
	require.ErrorIs(t, err, chat.ErrNoTurn, "another organization reads none")
	_, err = w.works.Work(ctx, w.org, grnOf("user", "other"), w.turn.ID)
	require.ErrorIs(t, err, chat.ErrNoTurn, "another person of it reads none")

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_id = gen_random_uuid() WHERE id = $1`, w.turn.ID)
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT claim_id::text FROM bot_chat_turns WHERE id = $1`, w.turn.ID).Scan(&w.turn.Cursor))
	_, err = w.works.Work(ctx, w.org, w.owner, w.turn.ID)
	require.ErrorIs(t, err, chat.ErrNoTurn, "the earlier hand-out's work is not the turn's")
	w.tell(chat.WorkReport{Claim: w.turn.Cursor, Steps: []chat.Step{{ID: "new", State: chat.StepRunning, StartedAt: time.Now()}}})
	work := w.read()
	assert.Empty(t, work.Name, "the new hand-out begins anew")
	require.Len(t, work.Steps, 1)
	assert.Equal(t, "new", work.Steps[0].ID)
}

func TestChatWork_WithoutTheKeyItsWordsAreDroppedAndItsStateKept(t *testing.T) {
	w := newWorkWorld(t, "workkeyless")
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	works := chatpg.NewWorks(documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).Scoped(seal.Conversations),
		slog.New(slog.NewJSONHandler(w.log, nil)))

	require.NoError(t, reported(works.ReportWork(context.Background(), w.bot, w.turn.ID, w.report())))

	work := w.read()
	assert.Empty(t, work.Name)
	assert.Equal(t, 1, work.StepCount)
	require.Len(t, work.Steps, 1)
	assert.Equal(t, chat.StepRunning, work.Steps[0].State)
	assert.Empty(t, work.Steps[0].Words)
	assert.Nil(t, work.Steps[0].Output)
	assert.Empty(t, found(t, w.pool, secret+" "))
	assert.Contains(t, w.log.String(), "words were dropped")
	assert.NotContains(t, w.log.String(), secret)

	w.tell(w.report())
	assert.Equal(t, secret+" name", w.read().Name, "with the key they are kept")
}

// A reading without the key says which steps did not open and gives the
// work another stamp, so that a stream reads them again; the log says it
// once however often it is read.
func TestChatWork_AReadingWithoutTheKeyIsMarkedAndSaidOnce(t *testing.T) {
	ctx := context.Background()
	w := newWorkWorld(t, "workaway")
	w.tell(w.report())
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	log := &lockedBuffer{}
	works := chatpg.NewWorks(documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).Scoped(seal.Conversations),
		slog.New(slog.NewJSONHandler(log, nil)))
	message := w.message(w.turn)
	read := func() chat.ViewedWork {
		v, err := works.WorkOf(ctx, w.org, w.owner, message, nil)
		require.NoError(t, err)
		require.Len(t, v.Work.Steps, 1)
		return v
	}

	away := read()
	read()
	assert.True(t, away.Work.Steps[0].Unopened)
	assert.Empty(t, away.Work.Name)
	assert.Equal(t, 1, strings.Count(log.String(), "could not be opened"))

	// A keyring holds a failure for a while, so the key's return is read
	// by a store that has it.
	back, err := w.works.WorkOf(ctx, w.org, w.owner, message, nil)
	require.NoError(t, err)
	assert.False(t, back.Work.Steps[0].Unopened)
	assert.Equal(t, secret+" name", back.Work.Name)
	assert.NotEqual(t, away.Stamp, back.Stamp)
}

func TestChatWork_ARotatedKeySealsItAgainAndUnsealingLeavesItSealed(t *testing.T) {
	ctx := context.Background()
	w := newWorkWorld(t, "workrotate")
	w.tell(w.report())
	mine := func() (keys []sealpg.SpaceKey) {
		all, err := w.docs.SpaceKeys(ctx)
		require.NoError(t, err)
		for _, k := range all {
			if k.Owner == w.org.String() {
				keys = append(keys, k)
			}
		}
		return keys
	}
	require.Len(t, mine(), 1)
	_, err := w.docs.Rotate(ctx, mine()[0])
	require.NoError(t, err)
	require.Equal(t, 1, underVersion(t, w.pool, "bot_chat_steps", 1))
	require.Equal(t, secret+" output", *w.read().Steps[0].Output, "the old version reads")

	// A report that names no output moves what is kept to the version
	// its words take.
	r := w.report()
	r.Name, r.Steps[0].Output = nil, nil
	w.tell(r)
	require.Equal(t, 1, underVersion(t, w.pool, "bot_chat_steps", 2))
	assert.Equal(t, secret+" output", *w.read().Steps[0].Output)

	require.Equal(t, 1, underVersion(t, w.pool, "bot_chat_works", 1))
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE owner_grn = $1`, w.org.String())
	require.NoError(t, w.docs.Seal(ctx))
	assert.Equal(t, 1, underVersion(t, w.pool, "bot_chat_works", 2), "the sealing moves a work's name")
	assert.Equal(t, secret+" name", w.read().Name)

	require.NoError(t, w.docs.Unseal(ctx))
	assert.Empty(t, found(t, w.pool, secret+" "), "a work is never in plaintext")
	assert.Equal(t, secret+" name", w.read().Name)
}

func TestChatWork_GoesWithItsChat(t *testing.T) {
	w := newWorkWorld(t, "workdelete")
	w.tell(w.report())
	rows := func() (int, int) {
		return countRows(t, w.pool, `SELECT count(*) FROM bot_chat_works WHERE turn_id = $1`, w.turn.ID),
			countRows(t, w.pool, `SELECT count(*) FROM bot_chat_steps WHERE turn_id = $1`, w.turn.ID)
	}
	works, steps := rows()
	require.Equal(t, []int{1, 1}, []int{works, steps})

	require.NoError(t, w.chats.Delete(context.Background(), w.org, w.owner.String(), w.bot.String()))

	works, steps = rows()
	assert.Equal(t, []int{0, 0}, []int{works, steps})
}

func TestChatWork_OutputIsRemovedSevenDaysAfterItWasTaken(t *testing.T) {
	ctx := context.Background()
	w := newWorkWorld(t, "worksweep")
	w.tell(w.report())
	age := func(d string) {
		execSQL(t, w.pool, `UPDATE bot_chat_steps SET output_at = now() - $1::interval WHERE turn_id = $2`, d, w.turn.ID)
		require.NoError(t, w.chats.ForgetOutputs(ctx))
	}

	age("6 days 23 hours")
	require.NotNil(t, w.read().Steps[0].Output)

	age("7 days 1 minute")
	step := w.read().Steps[0]
	assert.Nil(t, step.Output)
	assert.Equal(t, &chat.OutputCut{Bytes: int64(len(secret + " output"))}, step.Cut, "it says there was an output")
	assert.Equal(t, secret+" label", step.Words.Label, "the step stays")
}

func TestChatWork_ARepeatedOutputKeepsItsAge(t *testing.T) {
	ctx := context.Background()
	w := newWorkWorld(t, "workrepeat")
	r := w.report()
	w.tell(r)
	aged := func() int {
		return countRows(t, w.pool, `SELECT count(*) FROM bot_chat_steps WHERE output_at < now() - interval '5 days'`)
	}
	age := func(d string) {
		execSQL(t, w.pool, `UPDATE bot_chat_steps SET output_at = now() - $1::interval WHERE turn_id = $2`, d, w.turn.ID)
	}

	age("6 days")
	w.tell(r)
	assert.Equal(t, 1, aged(), "the same output again")

	more := secret + " output, and more"
	r.Steps[0].Output = &more
	w.tell(r)
	assert.Zero(t, aged(), "the control: another output is taken now")

	// An ended step's output that was removed stays removed.
	r.Steps[0].State, r.Steps[0].EndedAt = chat.StepDone, &r.Steps[0].StartedAt
	w.tell(r)
	age("8 days")
	require.NoError(t, w.chats.ForgetOutputs(ctx))
	w.tell(r)
	step := w.read().Steps[0]
	assert.Nil(t, step.Output)
	assert.Equal(t, &chat.OutputCut{Bytes: int64(len(more))}, step.Cut)
}

func TestChatWork_TheRemovalTakesMoreThanOneBatch(t *testing.T) {
	w := newWorkWorld(t, "workbatch")
	w.tell(w.report())
	execSQL(t, w.pool, `INSERT INTO bot_chat_steps (turn_id, step_id, state, started_at, output, output_size, output_at)
		SELECT $1, 'old' || n, 'done', now(), '\x00', 1, now() - interval '8 days'
		FROM generate_series(1, $2::int) n`, w.turn.ID, 2*chat.OutputForgetBatch+1)

	require.NoError(t, w.chats.ForgetOutputs(context.Background()))

	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_steps WHERE output IS NOT NULL`),
		"the one taken today alone is left")
}

func TestChatWork_IsCutToItsSizesAndCountsEveryStep(t *testing.T) {
	w := newWorkWorld(t, "worksizes")
	name := "a\u200d\ue0b0\ufe0f  name\n" + strings.Repeat("n", 80)
	start := time.Now()
	big := "head" + strings.Repeat("o", chat.StepOutputBytes) + "tail"
	r := chat.WorkReport{Claim: w.turn.Cursor, Name: &name, Steps: []chat.Step{{
		ID: "running", State: chat.StepRunning, StartedAt: start, Output: &big,
		Words: chat.StepWords{Name: strings.Repeat("가", 100), Label: strings.Repeat("l", 200), Command: strings.Repeat("c", 3000)},
	}}}
	for i := range chat.WorkSteps + 4 {
		output := strings.Repeat("x", chat.StepOutputBytes)
		step := chat.Step{ID: fmt.Sprintf("s%03d", i), State: chat.StepDone, StartedAt: start}
		if i >= chat.WorkSteps-8 {
			step.Output = &output
		}
		r.Steps = append(r.Steps, step)
	}
	w.tell(r)

	work := w.read()
	assert.Equal(t, "a name "+strings.Repeat("n", 53), work.Name, "one line of what draws, 60 characters")
	assert.Equal(t, chat.WorkSteps+5, work.StepCount)
	require.Len(t, work.Steps, chat.WorkSteps)
	first := work.Steps[0]
	assert.Equal(t, "running", first.ID, "a running step is not the oldest ended")
	assert.Equal(t, "s005", work.Steps[1].ID)
	assert.Equal(t, strings.Repeat("가", 42), first.Words.Name)
	assert.Len(t, first.Words.Label, 120)
	assert.Len(t, first.Words.Command, 2<<10)
	require.NotNil(t, first.Output)
	assert.Len(t, *first.Output, chat.StepOutputBytes)
	assert.True(t, strings.HasPrefix(*first.Output, "head") && strings.HasSuffix(*first.Output, "tail"))
	require.NotNil(t, first.Cut)
	assert.Equal(t, chat.OutputCut{At: chat.StepOutputBytes / 2, Bytes: int64(len(big))}, *first.Cut)

	kept := 0
	for _, s := range work.Steps {
		if s.Output != nil {
			kept += len(*s.Output)
		}
	}
	assert.Equal(t, chat.WorkOutputBytes, kept)
	require.NotNil(t, work.Steps[len(work.Steps)-1].Output, "the newest keeps its output")
	without := work.Steps[1]
	require.Nil(t, without.Output)
	assert.Nil(t, without.Cut, "a step that had no output says of none")
	lost := work.Steps[chat.WorkSteps-8]
	require.Nil(t, lost.Output)
	assert.Equal(t, &chat.OutputCut{Bytes: chat.StepOutputBytes}, lost.Cut, "one past the work's bytes says it had one")

	output := "late"
	w.tell(chat.WorkReport{Claim: w.turn.Cursor, Steps: []chat.Step{{
		ID: "s000", State: chat.StepDone, StartedAt: start, Output: &output, Words: chat.StepWords{Label: "late"},
	}}})
	again := w.read()
	assert.Equal(t, chat.WorkSteps+5, again.StepCount, "a dropped step is not counted again")
	assert.Len(t, again.Steps, chat.WorkSteps)
	assert.Equal(t, "s005", again.Steps[1].ID, "nor kept again")
	assert.Zero(t, countRows(t, w.pool,
		`SELECT count(*) FROM bot_chat_steps WHERE dropped AND (words IS NOT NULL OR output IS NOT NULL)`),
		"and nothing it says is stored")
}

// refusingRoot is a root key that answers err to what it is asked to
// open, while it holds one.
type refusingRoot struct {
	seal.Root
	err atomic.Pointer[error]
}

func (r *refusingRoot) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	if err := r.err.Load(); err != nil {
		return nil, *err
	}
	return r.Root.Unwrap(ctx, wrapped)
}

// storedStep is what the step's row holds of what a key opens.
func (w workWorld) storedStep() (stored struct {
	Words, Output []byte
	Version       int
	Cut           *int64
}) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(context.Background(),
		`SELECT words, output, coalesce(key_version, 0), cut_bytes FROM bot_chat_steps WHERE turn_id = $1 AND step_id = 's1'`,
		w.turn.ID).Scan(&stored.Words, &stored.Output, &stored.Version, &stored.Cut))
	return stored
}

// rotated answers a world whose step s1 stands under an older version of
// the organization's key than writes seal under.
func rotated(t *testing.T, name string) workWorld {
	t.Helper()
	ctx := context.Background()
	w := newWorkWorld(t, name)
	w.tell(w.report())
	keys, err := w.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		if k.Owner == w.org.String() {
			_, err = w.docs.Rotate(ctx, k)
			require.NoError(t, err)
		}
	}
	return w
}

// An older key that cannot be had, for whatever reason, costs no words
// and no output: the step's state is kept and the rest stands.
func TestChatWork_AnOldKeyThatCannotBeHadLeavesTheStepAsItStands(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		refuses error
		removed bool
	}{
		"refused":      {refuses: errorx.New(errorx.KindDataLoss, "transit: decrypt: HTTP 400")},
		"out-of-reach": {refuses: errorx.New(errorx.KindUnavailable, "the root key is out of reach")},
		"gone":         {removed: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := rotated(t, "workoldkey"+name)
			root := &refusingRoot{Root: fileRoot(t)}
			works := chatpg.NewWorks(documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)).Scoped(seal.Conversations), slog.New(slog.DiscardHandler))
			// The process has opened the version that writes and not the
			// one the step is under.
			opening := w.report()
			opening.Name, opening.Steps[0].ID = nil, "s2"
			require.NoError(t, reported(works.ReportWork(ctx, w.bot, w.turn.ID, opening)))
			before := w.storedStep()
			var wrapped string
			const row = ` FROM cowork_space_keys WHERE owner_grn = $1 AND version = $2`
			if c.refuses != nil {
				root.err.Store(&c.refuses)
			}
			if c.removed {
				// A version a message is under stays (000233).
				execSQL(t, w.pool, `UPDATE org_messages SET body = 'ping', body_sealed = NULL, key_version = 0 WHERE org_grn = $1`, w.org.String())
				require.NoError(t, w.pool.QueryRow(ctx, `SELECT wrapped`+row, w.org.String(), before.Version).Scan(&wrapped))
				execSQL(t, w.pool, `DELETE`+row, w.org.String(), before.Version)
			}
			r := w.report()
			r.Steps[0].Output, r.Steps[0].State = nil, chat.StepDone
			r.Steps[0].Words.Label = "a later label"

			require.NoError(t, reported(works.ReportWork(ctx, w.bot, w.turn.ID, r)))

			assert.Equal(t, before, w.storedStep())
			assert.Equal(t, 1, count(t, w.pool, "bot_chat_steps", "step_id = 's1' AND state = 'done'"))
			if c.removed {
				execSQL(t, w.pool, `INSERT INTO cowork_space_keys (org_grn, version, wrapped) VALUES ($1, $2, $3)`,
					w.org.String(), before.Version, wrapped)
			}
			step := w.read().Steps[0]
			assert.Equal(t, w.report().Steps[0].Words, step.Words)
			require.NotNil(t, step.Output)
			assert.Equal(t, secret+" output", *step.Output)
		})
	}
}

// Output its key does not open is dropped, and what it held in bytes
// stays.
func TestChatWork_OutputThatDoesNotOpenIsDroppedWithItsSize(t *testing.T) {
	w := rotated(t, "workbadoutput")
	execSQL(t, w.pool, `UPDATE bot_chat_steps SET output = set_byte(output, 20, get_byte(output, 20) # 1)`)
	r := w.report()
	r.Steps[0].Output = nil

	w.tell(r)

	step := w.read().Steps[0]
	assert.Nil(t, step.Output)
	require.NotNil(t, step.Cut)
	assert.Equal(t, int64(len(secret+" output")), step.Cut.Bytes)
	assert.Equal(t, r.Steps[0].Words, step.Words)
}
