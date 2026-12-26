package integration_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	botworkpg "github.com/garamsh/garam-server/platform/internal/botwork/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const workMarked = "CANARY-일이름-7f3a"

// namesWorld is a person with a bot, signed in on a PC.
type namesWorld struct {
	t       *testing.T
	pool    *pgxpool.Pool
	docs    *documentpg.Store
	store   *botworkpg.Store
	users   *userpg.Store
	log     *lockedBuffer
	owner   grn.GRN
	bot     grn.GRN
	session string
	now     time.Time
}

func newNamesWorld(t *testing.T, name string) *namesWorld {
	t.Helper()
	p := pool(t)
	w := &namesWorld{
		t: t, pool: p, docs: documentpg.New(p, yjsEngine(t), spaceKeys(t)), users: userpg.New(p), log: &lockedBuffer{},
		now: time.Now().UTC().Truncate(time.Microsecond),
	}
	w.store = botworkpg.New(p, w.docs.Scoped(seal.WorkNames), slog.New(slog.NewJSONHandler(w.log, nil)))
	w.owner = createPerson(t, w.users, name)
	w.bot = declarePersonal(t, botrecordpg.New(p), w.owner, "Reviewer").GRN
	w.session = w.signIn(w.owner)
	return w
}

// signIn is a PC of who signed in, by its session's id.
func (w *namesWorld) signIn(who grn.GRN) string {
	w.t.Helper()
	ctx := context.Background()
	token := uuid.NewString()
	sessions := authnpg.NewSessionStore(w.pool)
	require.NoError(w.t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
	s, err := sessions.Get(ctx, token)
	require.NoError(w.t, err)
	return s.ID
}

// named is a work of the world's bot, ended where state is not running.
func (w *namesWorld) named(id string, state botwork.State) botwork.Named {
	n := botwork.Named{Bot: w.bot, ID: id, Name: workMarked, State: state, StartedAt: w.now.Add(-time.Minute)}
	if state != botwork.Running {
		ended := w.now
		n.EndedAt = &ended
	}
	return n
}

// say reports at now with the revision after the one held, or all.
func (w *namesWorld) say(now time.Time, all bool, removed []string, changes ...botwork.Named) []grn.GRN {
	w.t.Helper()
	var held int64
	err := w.pool.QueryRow(context.Background(),
		`SELECT coalesce((SELECT revision FROM bot_work_pcs WHERE session_id = $1), 0)`, w.session).Scan(&held)
	require.NoError(w.t, err)
	_, refused, err := w.store.Report(context.Background(), botwork.Report{
		Session: w.session, Owner: w.owner, Revision: held + 1, All: all, Changes: changes, Removed: removed,
	}, now)
	require.NoError(w.t, err)
	return refused
}

// ids are the works the owner reads at now.
func (w *namesWorld) ids(now time.Time) []string {
	w.t.Helper()
	works, err := w.store.Mine(context.Background(), w.owner, nil, now)
	require.NoError(w.t, err)
	out := []string{}
	for _, n := range works {
		out = append(out, n.ID)
	}
	return out
}

func (w *namesWorld) rows() int {
	w.t.Helper()
	return countRows(w.t, w.pool, `SELECT count(*) FROM bot_work_names WHERE owner_grn = $1`, w.owner.String())
}

const (
	workOne = "work-one-0123456"
	workTwo = "work-two-0123456"
)

func TestBotWorkNames_AreSealedAndTheOwnersAlone(t *testing.T) {
	ctx := context.Background()
	w := newNamesWorld(t, "namesown")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running))

	mine, err := w.store.Mine(ctx, w.owner, &w.bot, w.now)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, workMarked, mine[0].Name)
	assert.Empty(t, found(t, w.pool, workMarked), "no table holds the name")

	other := createPerson(t, w.users, "namesown-other")
	none, err := w.store.Mine(ctx, other, nil, w.now)
	require.NoError(t, err)
	assert.Empty(t, none)
	_, err = w.store.Mine(ctx, other, &w.bot, w.now)
	assert.ErrorIs(t, err, botwork.ErrNoBot)

	// Another person naming the bot is refused and keeps nothing.
	theirs := w.signIn(other)
	_, refused, err := w.store.Report(ctx, botwork.Report{
		Session: theirs, Owner: other, Revision: 1, All: true, Changes: []botwork.Named{w.named(workTwo, botwork.Running)},
	}, w.now)
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{w.bot}, refused)
	assert.Equal(t, []string{workOne}, w.ids(w.now))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_work_names`))

	// A value moved to another row or bot does not open where it stands.
	w.say(w.now, false, nil, w.named(workTwo, botwork.Running))
	execSQL(t, w.pool, `UPDATE bot_work_names a SET name_sealed = b.name_sealed FROM bot_work_names b
		WHERE a.entry_id = $1 AND b.entry_id = $2`, workOne, workTwo)
	execSQL(t, w.pool, `UPDATE bot_work_names SET bot_grn = 'grn:root/iam/bot/pb-ffff' WHERE entry_id = $1`, workTwo)
	assert.Empty(t, w.ids(w.now))
	assert.Contains(t, w.log.String(), "a sealed work name does not open")
	assert.NotContains(t, w.log.String(), workMarked)
}

func TestBotWorkNames_AreNotWrittenWithoutAKey(t *testing.T) {
	w := newNamesWorld(t, "nameskeyless")
	keyless := botworkpg.New(w.pool, botworkpg.Keyless(), slog.New(slog.DiscardHandler))
	_, _, err := keyless.Report(context.Background(), botwork.Report{
		Session: w.session, Owner: w.owner, Revision: 1, All: true, Changes: []botwork.Named{w.named(workOne, botwork.Running)},
	}, w.now)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Zero(t, w.rows())
}

func TestBotWorkNames_GoAnHourAfterTheyEnd(t *testing.T) {
	ctx := context.Background()
	w := newNamesWorld(t, "nameshour")
	w.say(w.now, false, nil, w.named(workOne, botwork.Running), w.named(workTwo, botwork.Running))
	w.say(w.now, false, nil, w.named(workOne, botwork.Done))
	assert.Equal(t, []string{workTwo, workOne}, w.ids(w.now), "the running ones first")

	// Sent again later, the end keeps the time garam first took it.
	later := w.now.Add(30 * time.Minute)
	w.say(later, true, nil, w.named(workOne, botwork.Done), w.named(workTwo, botwork.Running))
	past := w.now.Add(botwork.Kept)
	require.NoError(t, w.store.Heard(ctx, w.session, later.Add(29*time.Minute)))
	assert.Equal(t, []string{workTwo, workOne}, w.ids(past.Add(-time.Second))[:2])
	require.NoError(t, w.store.Heard(ctx, w.session, past))
	assert.Equal(t, []string{workTwo}, w.ids(past), "read, the hour holds with no sweep")
	assert.Equal(t, 2, w.rows())
	require.NoError(t, w.store.Forget(ctx, past))
	assert.Equal(t, 1, w.rows())

	// The end of a work garam holds no row of brings none back.
	w.say(past, true, nil, w.named(workOne, botwork.Done), w.named(workTwo, botwork.Running))
	assert.Equal(t, 1, w.rows())

	// A PC silent for 90 seconds has no work running, until it is heard;
	// silent for an hour, it has nothing.
	quiet := past.Add(botwork.Silence)
	assert.Empty(t, w.ids(quiet))
	require.NoError(t, w.store.Heard(ctx, w.session, quiet))
	assert.Equal(t, []string{workTwo}, w.ids(quiet))
	gone := quiet.Add(botwork.Kept)
	require.NoError(t, w.store.Heard(ctx, w.session, gone))
	assert.Empty(t, w.ids(gone), "what is past is not heard back")
	require.NoError(t, w.store.Forget(ctx, gone))
	assert.Zero(t, w.rows())
}

func TestBotWorkNames_AllReplacesAndRemovedTakesBack(t *testing.T) {
	w := newNamesWorld(t, "namesall")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running), w.named(workTwo, botwork.Running))
	w.say(w.now, false, []string{workOne})
	assert.Equal(t, []string{workTwo}, w.ids(w.now))

	// A revision that is not the next one is not kept.
	held, _, err := w.store.Report(context.Background(), botwork.Report{
		Session: w.session, Owner: w.owner, Revision: 9, Removed: []string{workTwo},
	}, w.now)
	require.NoError(t, err)
	assert.EqualValues(t, 2, held)
	assert.Equal(t, []string{workTwo}, w.ids(w.now))

	// A name with nothing drawn left is kept as no entry.
	empty := w.named(workTwo, botwork.Running)
	empty.Name = ""
	w.say(w.now, false, nil, empty)
	assert.Zero(t, w.rows())

	w.say(w.now, true, nil, w.named(workOne, botwork.Running))
	w.say(w.now, true, nil)
	assert.Zero(t, w.rows())
}

func TestBotWorkNames_APCHasAtMostItsRows(t *testing.T) {
	w := newNamesWorld(t, "namescap")
	w.say(w.now, false, nil, w.named(workOne, botwork.Running))
	w.say(w.now, false, nil, w.named(workOne, botwork.Done))
	running := make([]botwork.Named, botwork.PerPC)
	for i := range running {
		running[i] = w.named(uuid.NewString(), botwork.Running)
	}
	w.say(w.now.Add(time.Second), false, nil, running...)
	assert.Equal(t, botwork.PerPC, w.rows())
	assert.NotContains(t, w.ids(w.now.Add(time.Second)), workOne, "the ended one went first")
}

// Each way a row goes takes it in the statement that takes what it hangs
// on, so a deletion that fails leaves both.
func TestBotWorkNames_GoWithTheirBotPersonAndPC(t *testing.T) {
	ctx := context.Background()
	for name, gone := range map[string]func(w *namesWorld){
		"the bot": func(w *namesWorld) {
			require.NoError(w.t, botrecordpg.New(w.pool).DeletePersonal(ctx, w.owner, w.bot, ""))
		},
		"the bot's owner": func(w *namesWorld) {
			other := createPerson(w.t, w.users, "namesowner-"+uuid.NewString()[:8])
			execSQL(w.t, w.pool, `UPDATE personal_bots SET owner_grn = $2 WHERE grn = $1`, w.bot.String(), other.String())
		},
		"the person": func(w *namesWorld) { require.NoError(w.t, w.users.Delete(ctx, w.owner)) },
		"the sign-in": func(w *namesWorld) {
			require.NoError(w.t, authnpg.NewSessionStore(w.pool).Revoke(ctx, w.owner, w.session))
		},
	} {
		w := newNamesWorld(t, "namesgone"+uuid.NewString()[:8])
		w.say(w.now, true, nil, w.named(workOne, botwork.Running))
		require.Equal(t, 1, w.rows(), name)
		gone(w)
		assert.Zero(t, w.rows(), name)
	}

	w := newNamesWorld(t, "namesfail")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running))
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `DELETE FROM personal_bots WHERE grn = $1`, w.bot.String())
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
	assert.Equal(t, 1, w.rows())
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM personal_bots WHERE grn = $1`, w.bot.String()))
}

// A registered bot's names are its owner's: who only holds it is
// refused, and a registration that ends takes them.
func TestBotWorkNames_OfARegisteredBotAreItsOwners(t *testing.T) {
	ctx := context.Background()
	w := newNamesWorld(t, "namesreg")
	reg := newRegistrationWorld(t, "namesreg-org")
	asked, err := reg.store.Request(ctx, reg.org, reg.owner, offer)
	require.NoError(t, err)
	_, err = reg.store.Approve(ctx, asked.GRN, asked.SoulVersion)
	require.NoError(t, err)

	named := w.named(workOne, botwork.Running)
	named.Bot = asked.GRN
	// reg.sender stands for a member who may host the bot and does not
	// own it.
	for who, refused := range map[grn.GRN]int{reg.sender: 1, reg.owner: 0} {
		w.owner, w.session = who, w.signIn(who)
		assert.Len(t, w.say(w.now, true, nil, named), refused, who.String())
		assert.Equal(t, 1-refused, w.rows(), who.String())
	}
	require.NoError(t, reg.store.End(ctx, asked.GRN))
	assert.Zero(t, w.rows())
}

// A name is under its owner's key, which stays while it is, and is never
// written in plaintext.
func TestBotWorkNames_StaySealedThroughRotationAndUnsealing(t *testing.T) {
	ctx := context.Background()
	w := newNamesWorld(t, "namesrotate")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running))
	all, err := w.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range all {
		if k.Owner == w.owner.String() {
			_, err = w.docs.Rotate(ctx, k)
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.docs.Seal(ctx))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_work_names WHERE key_version = 2`))
	assert.Equal(t, []string{workOne}, w.ids(w.now), "resealed, it opens")
	require.NoError(t, w.docs.Unseal(ctx))
	assert.Empty(t, found(t, w.pool, workMarked))
	assert.Equal(t, []string{workOne}, w.ids(w.now))
}

// A row whose key is gone loses its own name alone.
func TestBotWorkNames_ARowWhoseKeyIsGoneIsLeftOut(t *testing.T) {
	w := newNamesWorld(t, "nameslostkey")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running), w.named(workTwo, botwork.Running))
	execSQL(t, w.pool, `UPDATE bot_work_names SET key_version = 9 WHERE entry_id = $1`, workOne)

	assert.Equal(t, []string{workTwo}, w.ids(w.now))
	assert.Contains(t, w.log.String(), "a sealed work name does not open")
}

// What a slower replica's clock says does not take a PC's hearing back.
func TestBotWorkNames_APCsHearingDoesNotGoBack(t *testing.T) {
	ctx := context.Background()
	w := newNamesWorld(t, "namesclock")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running))
	heard := func() time.Time {
		var at time.Time
		require.NoError(t, w.pool.QueryRow(ctx,
			`SELECT heard_at FROM bot_work_pcs WHERE session_id = $1`, w.session).Scan(&at))
		return at.UTC()
	}

	earlier := w.now.Add(-time.Minute)
	require.NoError(t, w.store.Heard(ctx, w.session, earlier))
	assert.Equal(t, w.now, heard())
	w.say(earlier, true, nil, w.named(workOne, botwork.Running))
	assert.Equal(t, w.now, heard())
}

// A read holds no bot, so it does not wait for one a transaction holds.
func TestBotWorkNames_AReadWaitsOnNoHeldBot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w := newNamesWorld(t, "namesheld")
	w.say(w.now, true, nil, w.named(workOne, botwork.Running))
	held, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(context.Background()) }()
	_, err = held.Exec(ctx, `SELECT 1 FROM personal_bots WHERE grn = $1 FOR UPDATE`, w.bot.String())
	require.NoError(t, err)

	works, err := w.store.Mine(ctx, w.owner, &w.bot, w.now)

	require.NoError(t, err)
	assert.Len(t, works, 1)
}
