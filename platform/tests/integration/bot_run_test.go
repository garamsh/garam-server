package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// botRunWorld is an organization with a registered bot and a session of its
// owner's desktop.
// What bounds a run by who asked hangs on its kind, so one that goes on
// in place of given work is given work too, with everybody who asked.
func TestBotRun_WhatBeganItGoesOnWithTheRun(t *testing.T) {
	w := newBotRunWorld(t, "runkind")
	before := w.begin(w.beginning())
	on := uuid.NewString()
	execSQL(t, w.pool, `UPDATE bot_runs SET kind = 'given', outside = true, task_id = $2 WHERE id = $1`, before.ID, on)
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, before.ID, w.sender.String())

	w.quiet(before.ID)
	next := w.beginning()
	next.After = before.ID
	run := w.begin(next)
	assert.Equal(t, botrun.KindGiven, run.Kind)
	assert.True(t, run.Outside)
	askers, err := w.runs.Askers(t.Context(), run.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.owner.String(), w.sender.String()}, askers)
	assert.Equal(t, botrun.KindGiven, w.begin(next).Kind, "the same request again answers it")
	var kept string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT task_id::text FROM bot_runs WHERE id = $1`, run.ID).Scan(&kept))
	assert.Equal(t, on, kept, "and it names the task the run before was on")
}

type botRunWorld struct {
	registrationWorld
	t       *testing.T
	runs    *botrunpg.Store
	bot     grn.GRN
	session string
}

func newBotRunWorld(t *testing.T, name string) botRunWorld {
	t.Helper()
	w := botRunWorld{registrationWorld: newRegistrationWorld(t, name), t: t}
	w.runs = botrunpg.New(w.pool)
	w.bot = activeRegistration(t, w.registrationWorld, w.owner).GRN
	w.session = w.signIn(name)
	return w
}

// signIn is the ID of a new session of the owner.
func (w botRunWorld) signIn(token string) string {
	w.t.Helper()
	sessions := authnpg.NewSessionStore(w.pool)
	require.NoError(w.t, sessions.Create(w.t.Context(), token, &authn.Session{
		User: w.owner, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), Kind: authn.SessionBrowser,
	}))
	kept, err := sessions.Get(w.t.Context(), token)
	require.NoError(w.t, err)
	return kept.ID
}

func (w botRunWorld) beginning() botrun.Beginning {
	return botrun.Beginning{Org: w.org, Bot: w.bot, Owner: w.owner, Session: w.session, Request: uuid.NewString()}
}

func (w botRunWorld) begin(b botrun.Beginning) botrun.Standing {
	w.t.Helper()
	run, err := w.runs.Begin(w.t.Context(), b)
	require.NoError(w.t, err)
	return run
}

// standing is what a token naming run is read as from the session.
func (w botRunWorld) standing(run string) (botrun.Standing, error) {
	return w.runs.Standing(w.t.Context(), run, w.bot, botrun.Place{Session: w.session})
}

// quiet has run be unrenewed for longer than it may.
func (w botRunWorld) quiet(run string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_runs SET renewed_at = now() - interval '121 seconds' WHERE id = $1`, run)
}

// runEnded is how the run id ended, empty for one that is open.
func runEnded(t *testing.T, w registrationWorld, id string) string {
	t.Helper()
	var ended string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT coalesce(ended, '') FROM bot_runs WHERE id = $1`, id).Scan(&ended))
	return ended
}

func TestBotRun_ItStandsForItsBotAndItsPlaceAlone(t *testing.T) {
	w := newBotRunWorld(t, "runplace")
	run := w.begin(w.beginning())
	assert.Equal(t, botrun.Standing{ID: run.ID, Kind: botrun.KindOwner}, run)
	got, err := w.standing(run.ID)
	require.NoError(t, err)
	assert.Equal(t, run, got)

	for name, read := range map[string]struct {
		id  string
		bot grn.GRN
		at  botrun.Place
	}{
		"another bot":      {run.ID, grnOf("bot", "other"), botrun.Place{Session: w.session}},
		"another session":  {run.ID, w.bot, botrun.Place{Session: w.signIn("runplace-2")}},
		"an instance":      {run.ID, w.bot, botrun.Place{Instance: grnOf("instance", "i")}},
		"a run never made": {uuid.NewString(), w.bot, botrun.Place{Session: w.session}},
		"no ID":            {"run", w.bot, botrun.Place{Session: w.session}},
	} {
		_, err := w.runs.Standing(t.Context(), read.id, read.bot, read.at)
		assert.ErrorIs(t, err, botrun.ErrOver, name)
	}
	var askers []string
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT array_agg(who_grn) FROM bot_run_askers WHERE run_id = $1`, run.ID).Scan(&askers))
	assert.Equal(t, []string{w.owner.String()}, askers)
}

// The service a token is for is told of its run, and of no token once
// the run is over.
func TestBotRun_AServiceIsToldTheRunOfAToken(t *testing.T) {
	w := newBotRunWorld(t, "runintrospect")
	key := dpoptest.NewKey(t).Thumbprint(t)
	issuer, err := identity.NewIssuer(issuerURL, delegatedKey(t), authnpg.NewSessionStore(w.pool), nil,
		identity.WithDPoP(dpop.NewVerifier(dpoppg.New(w.pool), nil)), identity.WithRuns(w.runs),
		identity.WithBotOwners(registrationpg.New(w.pool, keySpace(t, w.pool)), orgsOn(w.pool), botrecordpg.New(w.pool)))
	require.NoError(t, err)
	run := w.begin(w.beginning())
	issued, err := issuer.IssueDelegation(t.Context(), identity.Delegation{
		Owner: w.owner, Bot: w.bot, Audience: identity.AudienceCodehub, Scope: []string{"codehub:repo.read"},
		ClientID: "desktop", SessionID: w.session, KeyThumbprint: key, Lifetime: time.Minute, BotRun: run.ID,
	})
	require.NoError(t, err)

	private := serviceKey(t)
	stack := &issuerStack{deviceStack: &deviceStack{pool: w.pool}, keys: identity.ServiceKeys{codehubSlug: {publicKey(t, private)}}}
	listener, codehub := stack.machineListener(t, issuer), installationOf(w.org.Identifier, codehubSlug)
	introspected := func() machinegen.Introspection {
		status, body := post(t, listener+"/oauth/introspect", url.Values{
			"token": {issued.Token}, "client_id": {codehub.String()}, "dpop_jkt": {key},
			"client_assertion":      {principalAssertion(t, private, codehub, "")},
			"client_assertion_type": {operator.ClientAssertionTypeJWT},
		})
		require.Equal(t, http.StatusOK, status, body)
		var got machinegen.Introspection
		require.NoError(t, json.Unmarshal([]byte(body), &got))
		return got
	}
	got := introspected()
	require.NotNil(t, got.BotRun)
	assert.Equal(t, run.ID, got.BotRun.String())

	require.NoError(t, w.runs.End(t.Context(), run.ID, w.bot, w.session, botrun.EndedStopped))
	assert.False(t, introspected().Active)
}

func TestBotRun_ARequestSentAgainMakesNoSecondRun(t *testing.T) {
	w := newBotRunWorld(t, "runagain")
	b := w.beginning()
	made := make([]string, 8)
	var all sync.WaitGroup
	for i := range made {
		all.Go(func() {
			run, err := w.runs.Begin(context.Background(), b)
			if assert.NoError(t, err) {
				made[i] = run.ID
			}
		})
	}
	all.Wait()
	for _, id := range made {
		assert.Equal(t, made[0], id)
	}

	marked := b
	marked.Outside = true
	_, err := w.runs.Begin(t.Context(), marked)
	assert.ErrorIs(t, err, botrun.ErrState, "the run it made has no mark")
	bySomebody := b
	bySomebody.ByPerson = true
	_, err = w.runs.Begin(t.Context(), bySomebody)
	assert.ErrorIs(t, err, botrun.ErrState, "the run it made is by no person")
	later := b
	later.After = uuid.NewString()
	_, err = w.runs.Begin(t.Context(), later)
	assert.ErrorIs(t, err, botrun.ErrState, "the run it made goes on in place of none")

	require.NoError(t, w.runs.End(t.Context(), made[0], w.bot, w.session, botrun.EndedDone))
	run := w.begin(b)
	assert.Equal(t, made[0], run.ID)
	assert.True(t, run.Stopping, "what it made is over, and is not begun again")
	_, err = w.standing(run.ID)
	assert.ErrorIs(t, err, botrun.ErrOver)
}

func TestBotRun_OneRunGoesOnInPlaceOfOneThatWasCutOff(t *testing.T) {
	w := newBotRunWorld(t, "runafter")
	outside := w.beginning()
	outside.Outside = true
	before := w.begin(outside)
	next := w.beginning()
	next.After = before.ID
	_, err := w.runs.Begin(t.Context(), next)
	require.ErrorIs(t, err, botrun.ErrState, "it still goes on")

	w.quiet(before.ID)
	elsewhere := next
	elsewhere.Session = w.signIn("runafter-2")
	_, err = w.runs.Begin(t.Context(), elsewhere)
	require.ErrorIs(t, err, botrun.ErrNotFound, "another session has no such run")

	// Both are sent at once, and then the first again.
	requests := []botrun.Beginning{next, next, next, next}
	made := make([]string, len(requests))
	var all sync.WaitGroup
	for i, b := range requests {
		all.Go(func() {
			run, err := w.runs.Begin(context.Background(), b)
			if assert.NoError(t, err) {
				made[i] = run.ID
				assert.True(t, run.Outside, "the mark is taken along")
			}
		})
	}
	all.Wait()
	for _, id := range made {
		assert.Equal(t, made[0], id)
	}
	assert.NotEqual(t, before.ID, made[0])

	twice := w.beginning()
	twice.After = before.ID
	_, err = w.runs.Begin(t.Context(), twice)
	assert.ErrorIs(t, err, botrun.ErrState, "one goes on in place of it already")
}

// Whether a person sent the words of the turn is the first run's to say:
// one that goes on in its place has what it had.
func TestBotRun_ByPersonGoesOnWithTheRun(t *testing.T) {
	w := newBotRunWorld(t, "runbyperson")
	for _, byPerson := range []bool{false, true} {
		b := w.beginning()
		b.ByPerson = byPerson
		before := w.begin(b)
		assert.Equal(t, byPerson, before.ByPerson)
		at, err := w.standing(before.ID)
		require.NoError(t, err)
		assert.Equal(t, byPerson, at.ByPerson)

		w.quiet(before.ID)
		next := w.beginning()
		next.After = before.ID
		run := w.begin(next)
		assert.Equal(t, byPerson, run.ByPerson)
		assert.Equal(t, run.ID, w.begin(next).ID, "the same request again answers it")
	}
}

// One that went quiet and that no sweep ended yet is ended as another goes
// on in its place, so a renewal on its way does not bring it back.
func TestBotRun_WhatAnotherGoesOnInPlaceOfIsEnded(t *testing.T) {
	w := newBotRunWorld(t, "runafterquiet")
	before := w.begin(w.beginning())
	w.quiet(before.ID)
	// The mark a renewal raised before is taken along.
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, before.ID)
	next := w.beginning()
	next.After = before.ID
	run := w.begin(next)
	assert.True(t, run.Outside)
	assert.Equal(t, "cut_off", runEnded(t, w.registrationWorld, before.ID))
	assert.Empty(t, runEnded(t, w.registrationWorld, run.ID))

	execSQL(t, w.pool, `UPDATE bot_runs SET renewed_at = now() WHERE id = $1`, before.ID)
	_, err := w.runs.Renew(t.Context(), before.ID, w.bot, w.session, true)
	assert.ErrorIs(t, err, botrun.ErrOver)
	_, err = w.standing(before.ID)
	assert.ErrorIs(t, err, botrun.ErrOver)
}

func TestBotRun_ASessionHasABoundOfOpenOnes(t *testing.T) {
	w := newBotRunWorld(t, "runbound")
	first := w.beginning()
	run := w.begin(first)
	execSQL(t, w.pool, `INSERT INTO bot_runs (org_grn, bot_grn, kind, session_id, request_id, renewed_at)
		SELECT org_grn, bot_grn, kind, session_id, gen_random_uuid(), now() FROM bot_runs, generate_series(3, $2) WHERE id = $1`,
		run.ID, botrun.MaxOpen)
	// Of those sent at once, one is the last there is room for.
	var made atomic.Int32
	var all sync.WaitGroup
	for range 4 {
		b := w.beginning()
		all.Go(func() {
			if _, err := w.runs.Begin(context.Background(), b); err == nil {
				made.Add(1)
			} else {
				assert.ErrorIs(t, err, botrun.ErrTooMany)
			}
		})
	}
	all.Wait()
	assert.EqualValues(t, 1, made.Load())
	assert.True(t, errorx.IsKind(botrun.ErrTooMany, errorx.KindResourceExhausted), "a 429")

	assert.Equal(t, run.ID, w.begin(first).ID, "the same request is answered the run it made")
	elsewhere := w.beginning()
	elsewhere.Session = w.signIn("runbound-2")
	w.begin(elsewhere)
	w.quiet(run.ID)
	next := w.beginning()
	next.After = run.ID
	w.begin(next)

	_, err := w.runs.Begin(t.Context(), w.beginning())
	require.ErrorIs(t, err, botrun.ErrTooMany)
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = 'done' WHERE after_id = $1`, run.ID)
	w.begin(w.beginning())
}

func TestBotRun_NoneGoesOnInPlaceOfOneThatEndedOtherwise(t *testing.T) {
	w := newBotRunWorld(t, "runafterend")
	for _, how := range []botrun.Ending{
		botrun.EndedDone, botrun.EndedFailed, botrun.EndedStopped, botrun.EndedNotBegun, botrun.EndedNotChosen,
	} {
		run := w.begin(w.beginning())
		require.NoError(t, w.runs.End(t.Context(), run.ID, w.bot, w.session, how))
		assert.Equal(t, string(how), runEnded(t, w.registrationWorld, run.ID))
		next := w.beginning()
		next.After = run.ID
		_, err := w.runs.Begin(t.Context(), next)
		assert.ErrorIs(t, err, botrun.ErrState, "%s", how)
	}

	stopped := w.begin(w.beginning())
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, stopped.ID)
	require.NoError(t, w.runs.End(t.Context(), stopped.ID, w.bot, w.session, botrun.EndedCutOff))
	next := w.beginning()
	next.After = stopped.ID
	_, err := w.runs.Begin(t.Context(), next)
	assert.ErrorIs(t, err, botrun.ErrState, "it was told to stop")
}

func TestBotRun_ItIsOverOnceItIsNotRenewed(t *testing.T) {
	w := newBotRunWorld(t, "runrenew")
	run := w.begin(w.beginning())
	execSQL(t, w.pool, `UPDATE bot_runs SET renewed_at = now() - interval '100 seconds' WHERE id = $1`, run.ID)
	got, err := w.runs.Renew(t.Context(), run.ID, w.bot, w.session, true)
	require.NoError(t, err)
	assert.True(t, got.Outside)
	got, err = w.runs.Renew(t.Context(), run.ID, w.bot, w.session, false)
	require.NoError(t, err)
	assert.True(t, got.Outside, "saying nothing takes no mark back")
	var fresh bool
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT renewed_at > now() - interval '60 seconds' FROM bot_runs WHERE id = $1`, run.ID).Scan(&fresh))
	assert.True(t, fresh)

	_, err = w.runs.Renew(t.Context(), run.ID, w.bot, w.signIn("runrenew-2"), false)
	assert.ErrorIs(t, err, botrun.ErrNotFound, "another session's")

	w.quiet(run.ID)
	_, err = w.standing(run.ID)
	assert.ErrorIs(t, err, botrun.ErrOver)
	_, err = w.runs.Renew(t.Context(), run.ID, w.bot, w.session, false)
	assert.ErrorIs(t, err, botrun.ErrOver, "one that went quiet does not come back")
}

func TestBotRun_AStopHasThirtySeconds(t *testing.T) {
	w := newBotRunWorld(t, "runstop")
	run := w.begin(w.beginning())
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '20 seconds' WHERE id = $1`, run.ID)
	got, err := w.runs.Renew(t.Context(), run.ID, w.bot, w.session, false)
	require.NoError(t, err)
	assert.True(t, got.Stopping)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '31 seconds' WHERE id = $1`, run.ID)
	_, err = w.standing(run.ID)
	assert.ErrorIs(t, err, botrun.ErrOver)
	_, err = w.runs.Renew(t.Context(), run.ID, w.bot, w.session, false)
	assert.ErrorIs(t, err, botrun.ErrOver)
}

func TestBotRun_AnEndStaysAndIsTheSessionsOwn(t *testing.T) {
	w := newBotRunWorld(t, "runend")
	run := w.begin(w.beginning())
	assert.ErrorIs(t, w.runs.End(t.Context(), run.ID, w.bot, w.signIn("runend-2"), botrun.EndedDone), botrun.ErrNotFound)
	assert.ErrorIs(t, w.runs.End(t.Context(), run.ID, grnOf("bot", "other"), w.session, botrun.EndedDone), botrun.ErrNotFound)
	assert.Empty(t, runEnded(t, w.registrationWorld, run.ID))

	require.NoError(t, w.runs.End(t.Context(), run.ID, w.bot, w.session, botrun.EndedDone))
	require.NoError(t, w.runs.End(t.Context(), run.ID, w.bot, w.session, botrun.EndedFailed))
	assert.Equal(t, "done", runEnded(t, w.registrationWorld, run.ID))
	_, err := w.standing(run.ID)
	assert.ErrorIs(t, err, botrun.ErrOver)
}

// Whatever writes the row, the mark is not lowered and an end is not
// undone.
func TestBotRun_TheRowGoesForwardAlone(t *testing.T) {
	w := newBotRunWorld(t, "runforward")
	b := w.beginning()
	b.Outside = true
	run := w.begin(b)
	for name, write := range map[string]string{
		"the mark is taken back": `UPDATE bot_runs SET outside = false WHERE id = $1`,
		"it is begun again":      `UPDATE bot_runs SET ended_at = NULL, ended = NULL WHERE id = $1`,
		"it ended otherwise":     `UPDATE bot_runs SET ended = 'stopped' WHERE id = $1`,
	} {
		if !strings.Contains(write, "outside") {
			require.NoError(t, w.runs.End(t.Context(), run.ID, w.bot, w.session, botrun.EndedDone))
		}
		_, err := w.pool.Exec(t.Context(), write, run.ID)
		assert.Error(t, err, name)
	}
}

// The bot's own credential and the session are held to naming a run from
// the first one on, and nothing else is.
func TestBotRun_ThePlaceAndTheBotNameTheirRunsFromTheFirstOn(t *testing.T) {
	w := newBotRunWorld(t, "runnames")
	at, other := botrun.Place{Session: w.session}, botrun.Place{Session: w.signIn("runnames-2")}
	secondBot := activeRegistration(t, w.registrationWorld, w.sender).GRN
	names := func(p botrun.Place) bool {
		held, err := w.runs.Names(t.Context(), p)
		require.NoError(t, err)
		return held
	}
	begun := func(bot grn.GRN) bool {
		held, err := w.runs.Begun(t.Context(), bot)
		require.NoError(t, err)
		return held
	}
	assert.False(t, names(at))
	assert.False(t, begun(w.bot))

	w.begin(w.beginning())
	w.begin(w.beginning())
	assert.True(t, names(at))
	assert.True(t, begun(w.bot))
	assert.False(t, names(other))
	assert.False(t, begun(secondBot))

	require.NoError(t, w.runs.Named(t.Context(), other))
	require.NoError(t, w.runs.Named(t.Context(), other), "it is kept once")
	assert.True(t, names(other))
	require.NoError(t, w.runs.Named(t.Context(), botrun.Place{Session: uuid.NewString()}), "a session that went")

	instance := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	assert.False(t, names(botrun.Place{Instance: instance}))
	since, err := w.runs.Since(t.Context(), []grn.GRN{instance})
	require.NoError(t, err)
	assert.Empty(t, since)
	require.NoError(t, w.runs.Named(t.Context(), botrun.Place{Instance: instance}))
	assert.True(t, names(botrun.Place{Instance: instance}))
	since, err = w.runs.Since(t.Context(), []grn.GRN{instance, grnOf("instance", "none")})
	require.NoError(t, err)
	require.Len(t, since, 1)
	assert.WithinDuration(t, time.Now(), since[instance], time.Minute)
}

// A place put back to a release that names no runs is one that never
// named one, once the person who may has it be so, and a line of the
// organization's log says it where anything was forgotten.
func TestBotRun_AnEarlierReleaseIsPutBack(t *testing.T) {
	w := newBotRunWorld(t, "runforget")
	second := w.signIn("runforget-2")
	theirs := activeRegistration(t, w.registrationWorld, w.sender).GRN
	instances := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 2)
	w.begin(w.beginning())
	execSQL(t, w.pool, `INSERT INTO bot_run_places (bot_grn) VALUES ($1)`, theirs.String())
	sessions := authnpg.NewSessionStore(w.pool)
	require.NoError(t, sessions.Create(t.Context(), "runforget-3", &authn.Session{
		User: w.sender, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), Kind: authn.SessionBrowser,
	}))
	another, err := sessions.Get(t.Context(), "runforget-3")
	require.NoError(t, err)
	places := []botrun.Place{{Session: w.session}, {Session: second}, {Session: another.ID}, {Instance: instances[0]}, {Instance: instances[1]}}
	for _, at := range places {
		require.NoError(t, w.runs.Named(t.Context(), at))
	}
	left := func() []bool {
		var held []bool
		for _, at := range places {
			names, err := w.runs.Names(t.Context(), at)
			require.NoError(t, err)
			held = append(held, names)
		}
		for _, b := range []grn.GRN{w.bot, theirs} {
			begun, err := w.runs.Begun(t.Context(), b)
			require.NoError(t, err)
			held = append(held, begun)
		}
		return held
	}
	since, err := w.runs.Since(t.Context(), []grn.GRN{w.bot, instances[0], w.org})
	require.NoError(t, err)
	assert.Len(t, since, 2)
	recorded := func() (lines []string) {
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT coalesce(array_agg(kind || ' ' || item ORDER BY id), '{}') FROM org_changes
			WHERE org_grn = $1 AND operation LIKE 'forget%'`, w.org.String()).Scan(&lines))
		return lines
	}
	as := func(operation string) context.Context {
		return orgchange.With(t.Context(), orgchange.Act{Operation: operation, ActorKind: orgchange.Person, Actor: w.owner.String()})
	}

	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	runs := botrunpg.New(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = shipped.PrepareConn }))
	require.NoError(t, runs.ForgetBot(as("forgetRegisteredBotRuns"), w.org, w.bot, w.owner))
	assert.Equal(t, []bool{false, false, true, true, true, false, true}, left())
	require.NoError(t, runs.ForgetInstance(as("forgetInstanceBotRuns"), w.org, instances[0]))
	assert.Equal(t, []bool{false, false, true, false, true, false, true}, left())
	want := []string{"bots " + w.bot.String(), "apps " + instances[0].String()}
	assert.Equal(t, want, recorded())
	require.NoError(t, runs.ForgetBot(as("forgetRegisteredBotRuns"), w.org, w.bot, w.owner))
	require.NoError(t, runs.ForgetInstance(as("forgetInstanceBotRuns"), w.org, instances[0]))
	assert.Equal(t, want, recorded(), "nothing was forgotten")

	w.begin(w.beginning())
	assert.Equal(t, []bool{true, false, true, false, true, true, true}, left(), "the next run names both again")
}

func TestBotRun_TheSweepEndsWhatNobodyHolds(t *testing.T) {
	w := newBotRunWorld(t, "runsweep")
	held, quiet, stopping, stopped := w.begin(w.beginning()), w.begin(w.beginning()), w.begin(w.beginning()), w.begin(w.beginning())
	w.quiet(quiet.ID)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '20 seconds' WHERE id = $1`, stopping.ID)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '31 seconds' WHERE id = $1`, stopped.ID)
	gone := w.beginning()
	gone.Session = w.signIn("runsweep-2")
	left := w.begin(gone)
	execSQL(t, w.pool, `DELETE FROM sessions WHERE id = $1`, gone.Session)

	require.NoError(t, w.runs.EndQuiet(t.Context()))
	for _, tc := range []struct{ name, id, want string }{
		{"renewed", held.ID, ""}, {"quiet", quiet.ID, "cut_off"}, {"just told to stop", stopping.ID, ""},
		{"told to stop", stopped.ID, "stopped"}, {"its session went", left.ID, "cut_off"},
	} {
		assert.Equal(t, tc.want, runEnded(t, w.registrationWorld, tc.id), tc.name)
	}

	next := w.beginning()
	next.After = quiet.ID
	run := w.begin(next)
	execSQL(t, w.pool, `ALTER TABLE bot_runs DISABLE TRIGGER bot_runs_only_forward`)
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now() - interval '91 days' WHERE id = $1`, quiet.ID)
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now() - interval '89 days' WHERE id = $1`, stopped.ID)
	execSQL(t, w.pool, `ALTER TABLE bot_runs ENABLE TRIGGER bot_runs_only_forward`)
	require.NoError(t, w.runs.Forget(t.Context()))
	var kept []string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT array_agg(id::text) FROM bot_runs WHERE org_grn = $1`, w.org.String()).Scan(&kept))
	assert.ElementsMatch(t, []string{held.ID, stopping.ID, stopped.ID, left.ID, run.ID}, kept)
}

// place is the instance the bot is placed on.
func (w workWorld) place() grn.GRN {
	w.t.Helper()
	var instance string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT instance_grn FROM placed_bots WHERE grn = $1`, w.bot.String()).Scan(&instance))
	at, err := grn.Parse(instance)
	require.NoError(w.t, err)
	return at
}

// chatRun is what a token naming run is read as from the bot's cluster.
func (w workWorld) chatRun(run string) (botrun.Standing, error) {
	w.t.Helper()
	return botrunpg.New(w.pool).Standing(w.t.Context(), run, w.bot, botrun.Place{Instance: w.place()})
}

// A connector is told of the runs of a bot placed on it, now, and that
// one told to stop does not stand.
func TestBotRun_AConnectorIsToldWhetherItStands(t *testing.T) {
	w := newWorkWorld(t, "chatrunstands")
	at, runs := w.place(), botrunpg.New(w.pool)
	stands, err := runs.Stands(t.Context(), w.turn.Run, w.bot, at)
	require.NoError(t, err)
	assert.True(t, stands)
	for name, asked := range map[string]struct {
		id      string
		bot, at grn.GRN
	}{
		"never made": {uuid.NewString(), w.bot, at}, "no ID": {"run", w.bot, at},
		"another bot": {w.turn.Run, grnOf("bot", "other"), at}, "another instance": {w.turn.Run, w.bot, grnOf("instance", "other")},
	} {
		_, err := runs.Stands(t.Context(), asked.id, asked.bot, asked.at)
		assert.ErrorIs(t, err, botrun.ErrNotFound, name)
	}

	require.NoError(t, w.works.Stop(t.Context(), w.org, w.owner, w.message(w.turn)))
	stands, err = runs.Stands(t.Context(), w.turn.Run, w.bot, at)
	require.NoError(t, err)
	assert.False(t, stands, "told to stop")

	execSQL(t, w.pool, `INSERT INTO instances (grn, installation_grn, org_grn, name, description, kind, created_by, created_at)
		SELECT grn || 'x', installation_grn, org_grn, 'other', '', kind, created_by, now() FROM instances WHERE grn = $1`, at.String())
	execSQL(t, w.pool, `UPDATE bot_declarations SET instance_grn = instance_grn || 'x' WHERE id = $1`, w.bot.Identifier)
	_, err = runs.Stands(t.Context(), w.turn.Run, w.bot, at)
	assert.ErrorIs(t, err, botrun.ErrNotFound, "it is placed on another instance")
	execSQL(t, w.pool, `UPDATE bot_declarations SET instance_grn = $2 WHERE id = $1`, w.bot.Identifier, at.String())

	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	_, err = runs.Stands(t.Context(), w.turn.Run, w.bot, at)
	assert.ErrorIs(t, err, botrun.ErrNotFound, "its declaration went")
}

// The connector reaches the route that tells it.
func TestBotRun_TheConnectorReachesTheRouteThatTellsIt(t *testing.T) {
	var reaches bool
	require.NoError(t, pool(t).QueryRow(t.Context(),
		`SELECT 'GET /bots/{bot}/runs/{run}' = ANY (machine_operations) FROM apps WHERE slug = $1`, connectorSlug).Scan(&reaches))
	assert.True(t, reaches)
}

func TestBotRun_AChatTurnsRunLivesAsLongAsItsHandOut(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(w workWorld)
		want string
	}{
		"answered": {func(w workWorld) { require.NoError(w.t, w.chats.CompleteTurn(w.t.Context(), w.bot, w.turn.Cursor)) }, "done"},
		"refused":  {func(w workWorld) { require.NoError(w.t, w.chats.RefuseTurn(w.t.Context(), w.bot, w.turn.ID)) }, "not_begun"},
		"deleted":  {func(w workWorld) { execSQL(w.t, w.pool, `DELETE FROM bot_chat_turns WHERE id = $1`, w.turn.ID) }, "stopped"},
		"stopped and completed": {func(w workWorld) {
			require.NoError(w.t, w.works.Stop(w.t.Context(), w.org, w.owner, w.message(w.turn)))
			require.NoError(w.t, w.chats.CompleteTurn(w.t.Context(), w.bot, w.turn.Cursor))
		}, "stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorkWorld(t, "chatrun"+strings.ReplaceAll(name, " ", ""))
			run, err := w.chatRun(w.turn.Run)
			require.NoError(t, err)
			assert.Equal(t, botrun.Standing{ID: w.turn.Run, Kind: botrun.KindChat}, run)

			tc.end(w)
			assert.Equal(t, tc.want, runEnded(t, w.registrationWorld, w.turn.Run))
			_, err = w.chatRun(w.turn.Run)
			assert.ErrorIs(t, err, botrun.ErrOver)
		})
	}
}

// A turn given back unread was handed to nobody, so however often its bot
// polls while garam cannot ask whether its writer may chat, no run of it
// is kept.
func TestBotRun_ATurnGivenBackKeepsNoRun(t *testing.T) {
	w := newWorkWorld(t, "chatrunback")
	runs := func() int {
		return countRows(t, w.pool, `SELECT count(*) FROM bot_runs WHERE turn_id = $1`, w.turn.ID)
	}
	require.Equal(t, 1, runs())
	for range 3 {
		require.NoError(t, w.chats.UnclaimTurn(t.Context(), w.bot, w.turn.Cursor))
		assert.Zero(t, runs())
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_run_askers WHERE run_id = $1`, w.turn.Run))
		again, err := w.chats.ClaimTurn(t.Context(), w.bot, "key-1")
		require.NoError(t, err)
		require.NotNil(t, again)
		w.turn = again
	}
	assert.Equal(t, 1, runs())
}

func TestBotRun_AChatTurnHandedOutAgainHasAnotherRun(t *testing.T) {
	w := newWorkWorld(t, "chatrunagain")
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now() - interval '1 second' WHERE id = $1`, w.turn.ID)
	again, err := w.chats.ClaimTurn(t.Context(), w.bot, "key-2")
	require.NoError(t, err)
	require.Equal(t, w.turn.ID, again.ID)
	assert.NotEqual(t, w.turn.Run, again.Run)
	assert.Equal(t, "cut_off", runEnded(t, w.registrationWorld, w.turn.Run))
	_, err = w.chatRun(again.Run)
	assert.NoError(t, err)
}

func TestBotRun_AStoppedChatTurnTellsItsRunToStop(t *testing.T) {
	w := newWorkWorld(t, "chatrunstop")
	require.NoError(t, w.works.Stop(t.Context(), w.org, w.owner, w.message(w.turn)))
	run, err := w.chatRun(w.turn.Run)
	require.NoError(t, err)
	assert.True(t, run.Stopping)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() - interval '31 seconds' WHERE id = $1`, w.turn.Run)
	_, err = w.chatRun(w.turn.Run)
	assert.ErrorIs(t, err, botrun.ErrOver)
}

// A run that goes on in place of another is asked for by who asked for
// that one, and is on what it was on.
func TestBotRun_WhoAskedGoesOnWithTheRun(t *testing.T) {
	w := newBotRunWorld(t, "runaskers")
	before := w.begin(w.beginning())
	also, on := grnOf("user", "runaskers-also").String(), uuid.NewString()
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, before.ID, also)
	execSQL(t, w.pool, `UPDATE bot_runs SET task_id = $2 WHERE id = $1`, before.ID, on)
	w.quiet(before.ID)
	next := w.beginning()
	next.After = before.ID

	made := w.begin(next)

	who, err := w.runs.Askers(t.Context(), made.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.owner.String(), also}, who)
	var kept string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT task_id::text FROM bot_runs WHERE id = $1`, made.ID).Scan(&kept))
	assert.Equal(t, on, kept)
}
