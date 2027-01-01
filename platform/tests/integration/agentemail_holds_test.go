package integration_test

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// late is a DNS that answers the MX question only once told to, and
// says how many are waiting for it.
type late struct {
	*dns
	waiting *atomic.Int32
	answer  chan struct{}
}

func newLate(d *dns) late { return late{d, &atomic.Int32{}, make(chan struct{})} }

func (l late) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	l.waiting.Add(1)
	select {
	case <-l.answer:
		return l.dns.LookupMX(ctx, name)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// organizations makes n organizations more and answers them.
func (w *emailWorld) organizations(n int) []grn.GRN {
	w.t.Helper()
	var out []grn.GRN
	for i := range n {
		id := fmt.Sprintf("org-%02d", i)
		createOrgs(w.t, w.pool, id)
		out = append(out, orgRootGRN(id))
	}
	return out
}

func TestAgentEmail_HoldsNoDatabaseConnectionWhileItAsks(t *testing.T) {
	w := newEmailWorld(t)
	orgs := w.organizations(20)
	config := w.pool.Config()
	config.MaxConns = 4
	small, err := pgxpool.NewWithConfig(t.Context(), config)
	require.NoError(t, err)
	t.Cleanup(small.Close)
	slow := newLate(w.dns)
	service := agentemail.NewService(agentemailpg.New(small), w.domains, slow,
		agentemail.Config{MaxPending: 100}, func() time.Time { return w.now })
	var connecting sync.WaitGroup
	for i, org := range orgs {
		connecting.Go(func() {
			_, err := service.Connect(t.Context(), org, by(org), fmt.Sprintf("n%d.example", i), true)
			assert.NoError(t, err)
		})
	}
	defer connecting.Wait()
	defer close(slow.answer)
	require.Eventually(t, func() bool { return slow.waiting.Load() == 20 },
		10*time.Second, 10*time.Millisecond, "all twenty wait for the DNS at once")

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err = small.Exec(ctx, `SELECT 1`)

	assert.NoError(t, err)
}

func TestAgentEmail_AnswersASecondConnectingOfANameAtOnce(t *testing.T) {
	w := newEmailWorld(t)
	slow := newLate(w.dns)
	service := agentemail.NewService(w.store, w.domains, slow,
		agentemail.Config{MaxPending: 1}, func() time.Time { return w.now })
	first := make(chan error, 1)
	go func() {
		_, err := service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
		first <- err
	}()
	require.Eventually(t, func() bool { return slow.waiting.Load() == 1 },
		10*time.Second, 10*time.Millisecond)

	_, second := service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
	_, other := service.Connect(t.Context(), w.b, by(w.b), "other.example", true)
	taken, most, err := service.Occupied(t.Context())
	require.NoError(t, w.store.Release(t.Context(), "agents.example", w.now, func(context.Context) error {
		t.Error("the name was taken off while it is asked about")
		return nil
	}))

	assert.ErrorIs(t, second, agentemail.ErrConnecting)
	assert.ErrorIs(t, other, agentemail.ErrLimit, "what is being asked takes a place")
	require.NoError(t, err)
	assert.Equal(t, [2]int{1, 1}, [2]int{taken, most})
	assert.EqualValues(t, 1, slow.waiting.Load(), "neither was asked of")
	close(slow.answer)
	require.NoError(t, <-first)
}

func TestAgentEmail_RefusesRatherThanWaitsForANamesLock(t *testing.T) {
	w := newEmailWorld(t)
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(t.Context()) }()
	_, err = tx.Exec(t.Context(),
		`SELECT pg_advisory_xact_lock(hashtextextended('email domain agents.example', 0))`)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err = w.service.Connect(ctx, w.a, by(w.a), "agents.example", true)

	require.NoError(t, ctx.Err())
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
}

func TestAgentEmail_LimitsAPersonOverTheirOrganizations(t *testing.T) {
	w := newEmailWorld(t)
	orgs := w.organizations(3)
	service := w.over(w.domains)
	amy := by(w.a)
	for i := range agentemail.MaxPendingPerPerson {
		_, err := service.Connect(t.Context(), orgs[i%3], amy, fmt.Sprintf("n%d.example", i), false)
		require.NoError(t, err)
	}

	_, err := service.Connect(t.Context(), w.a, amy, "more.example", false)
	require.ErrorIs(t, err, agentemail.ErrLimit)
	_, err = service.Connect(t.Context(), w.a, by(w.b), "more.example", false)
	require.NoError(t, err, "another person")
}

func TestAgentEmail_LimitsAPersonsConnectingsOfAnHour(t *testing.T) {
	w := newEmailWorld(t)
	w.dns.mx["taken.example"] = "mail.elsewhere.test"
	amy := by(w.a)
	for range agentemail.MaxConnectsHourly {
		_, err := w.service.Connect(t.Context(), w.a, amy, "taken.example", true)
		require.ErrorIs(t, err, agentemail.ErrInUse)
	}

	_, err := w.service.Connect(t.Context(), w.b, amy, "other.example", true)

	assert.ErrorIs(t, err, agentemail.ErrLimit)
}

func TestAgentEmail_LimitsTheDeploymentsConnectingsOfAnHour(t *testing.T) {
	w := newEmailWorld(t)
	execSQL(t, w.pool, `INSERT INTO email_connects (id, org_grn, by_grn, name, at, unsettled, counted)
		SELECT gen_random_uuid(), 'gone', 'gone', 'n' || i || '.example', $1, false, true
		FROM generate_series(1, $2::int) i`, w.now, agentemail.MaxConnectsHourlyAll)

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
	require.ErrorIs(t, err, agentemail.ErrLimit)

	w.now = w.now.Add(time.Hour)
	w.connect(w.a, "agents.example")
}

// faulty is a mail service that fails where it is told to.
type faulty struct {
	*memory.Domains
	// lost makes the next Add tell the name and then fail, as where the
	// answer is lost.
	lost, refused, kept *atomic.Bool
}

func newFaulty(d *memory.Domains) faulty {
	return faulty{d, &atomic.Bool{}, &atomic.Bool{}, &atomic.Bool{}}
}

var errNoAnswer = errorx.New(errorx.KindUnavailable, "the mail service did not answer")

func (f faulty) Add(ctx context.Context, name string) (bool, error) {
	if f.refused.Load() {
		return false, errNoAnswer
	}
	made, err := f.Domains.Add(ctx, name)
	if f.lost.CompareAndSwap(true, false) {
		return false, errNoAnswer
	}
	return made, err
}

func (f faulty) Remove(ctx context.Context, name string) error {
	if f.kept.Load() {
		return errNoAnswer
	}
	return f.Domains.Remove(ctx, name)
}

func TestAgentEmail_CountsNoConnectingTheServiceFailed(t *testing.T) {
	w := newEmailWorld(t)
	mail := newFaulty(w.domains)
	mail.refused.Store(true)
	service := w.over(mail)
	for range agentemail.MaxConnectsHourly + 1 {
		_, err := service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
		require.ErrorIs(t, err, errNoAnswer)
	}

	mail.refused.Store(false)
	_, err := service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)

	assert.NoError(t, err)
}

func TestAgentEmail_TakesOffANameWhoseAnswerWasLost(t *testing.T) {
	w := newEmailWorld(t)
	mail := newFaulty(w.domains)
	mail.lost.Store(true)

	_, err := w.over(mail).Connect(t.Context(), w.a, by(w.a), "agents.example", true)

	require.ErrorIs(t, err, errNoAnswer)
	assert.False(t, w.domains.Has("agents.example"))
}

func TestAgentEmail_TakesOffLaterANameItCouldNotTakeOffThen(t *testing.T) {
	w := newEmailWorld(t)
	w.dns.mx["taken.example"] = "mail.elsewhere.test"
	mail := newFaulty(w.domains)
	mail.kept.Store(true)
	service := w.over(mail)
	_, err := service.Connect(t.Context(), w.a, by(w.a), "taken.example", true)
	require.ErrorIs(t, err, agentemail.ErrInUse)
	require.True(t, w.domains.Has("taken.example"))

	require.ErrorIs(t, service.Sweep(t.Context()), errNoAnswer)
	mail.kept.Store(false)
	require.NoError(t, service.Sweep(t.Context()))

	assert.False(t, w.domains.Has("taken.example"))
}

// A request whose process dies leaves its hold, and the name at the
// service.
func TestAgentEmail_TakesOffANameARequestNeverCameBackFor(t *testing.T) {
	w := newEmailWorld(t)
	require.NoError(t, w.store.Reserve(t.Context(), agentemail.Hold{
		ID: uuid.New(), Org: w.a, By: by(w.a), Name: "agents.example",
		At: w.now, Until: w.now.Add(time.Minute),
	}, 5))
	_, err := w.domains.Add(t.Context(), "agents.example")
	require.NoError(t, err)

	w.sweep(30 * time.Second)
	require.True(t, w.domains.Has("agents.example"), "the request may still come back")
	w.sweep(time.Minute)

	assert.False(t, w.domains.Has("agents.example"))
}

func TestAgentEmail_LeavesANameSomebodyElsePutAtTheService(t *testing.T) {
	w := newEmailWorld(t)
	w.domains.Put("agents.example")
	w.dns.mx["agents.example"] = "mail.elsewhere.test"

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
	require.ErrorIs(t, err, agentemail.ErrInUse)
	d, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", false)
	require.NoError(t, err)
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, d.ID))
	w.sweep(time.Minute)

	assert.True(t, w.domains.Has("agents.example"))
}

// seenAndConnected is a domain of an organization that is connected.
func (w *emailWorld) seenAndConnected(org grn.GRN, name string) agentemail.Domain {
	w.t.Helper()
	d := w.connect(org, name)
	w.domains.See(name)
	w.dns.write(d)
	w.sweep(0)
	require.Equal(w.t, agentemail.StateConnected, w.state(d))
	return d
}

func (w *emailWorld) signing(d agentemail.Domain) string {
	w.t.Helper()
	got, err := w.store.Get(w.t.Context(), d.Org, d.ID)
	require.NoError(w.t, err)
	require.Len(w.t, got.Records.Signing, 1)
	return got.Records.Signing[0].Name
}

func TestAgentEmail_MakesAgainANameTheServiceGaveUpOnce(t *testing.T) {
	w := newEmailWorld(t)
	d := w.seenAndConnected(w.a, "agents.example")
	waiting := w.connect(w.b, "agents.example")
	first := w.signing(d)

	w.domains.Say(d.Name, agentemail.SightFailed)
	w.sweep(time.Hour)

	assert.Equal(t, agentemail.StateDoubted, w.state(d), "it signs nothing")
	second := w.signing(d)
	assert.NotEqual(t, first, second)
	assert.Equal(t, second, w.signing(waiting), "every row of the name")

	w.domains.Say(d.Name, agentemail.SightFailed)
	w.sweep(time.Hour)
	assert.Equal(t, agentemail.StateStopped, w.state(d))
	assert.Equal(t, second, w.signing(d), "not twice in a day")

	w.sweep(24 * time.Hour)
	assert.NotEqual(t, second, w.signing(d))

	// Its owner writes the new records.
	got, err := w.store.Get(t.Context(), d.Org, d.ID)
	require.NoError(t, err)
	w.dns.write(got)
	w.sweep(time.Hour)
	assert.Equal(t, agentemail.StateConnected, w.state(d))
}

func TestAgentEmail_ShowsTheNewRecordsToWhoPresses(t *testing.T) {
	w := newEmailWorld(t)
	d := w.seenAndConnected(w.a, "agents.example")
	first := w.signing(d)
	w.domains.Say(d.Name, agentemail.SightFailed)
	w.now = w.now.Add(time.Hour)

	looked, err := w.service.Press(t.Context(), w.a, d.ID)

	require.NoError(t, err)
	require.Len(t, looked.Records.Signing, 1)
	assert.NotEqual(t, first, looked.Records.Signing[0].Name)
}

func TestAgentEmail_MakesNoNameAgainWhoseValueItHasNotSeen(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")
	first := w.signing(d)
	w.domains.Say(d.Name, agentemail.SightFailed)

	w.sweep(time.Hour)

	assert.Equal(t, first, w.signing(d))
}

func TestAgentEmail_GoesOnMakingANameAgainUntilItHasIt(t *testing.T) {
	w := newEmailWorld(t)
	d := w.seenAndConnected(w.a, "agents.example")
	first := w.signing(d)
	mail := newFaulty(w.domains)
	mail.refused.Store(true)
	service := w.over(mail)
	w.domains.Say(d.Name, agentemail.SightFailed)
	w.now = w.now.Add(time.Hour)
	require.ErrorIs(t, service.Sweep(t.Context()), errNoAnswer)
	require.False(t, w.domains.Has(d.Name))

	mail.refused.Store(false)
	w.now = w.now.Add(time.Hour)
	_ = service.Sweep(t.Context())

	assert.True(t, w.domains.Has(d.Name))
	assert.NotEqual(t, first, w.signing(d))
}

func TestAgentEmail_SaysWhatTheServiceDidNotAnswer(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")
	require.NoError(t, w.domains.Remove(t.Context(), d.Name))

	err := w.service.Sweep(t.Context())

	require.Error(t, err)
	assert.ErrorContains(t, err, "the mail service has no name of email domain "+d.ID.String())
	assert.Equal(t, agentemail.StatePending, w.state(d))
}

// hanging is a DNS that never answers for the names under one.
type hanging struct {
	*dns
	of string
}

func (h hanging) LookupTXT(ctx context.Context, name string) ([]string, error) {
	if name == "_garam."+h.of+"." {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return h.dns.LookupTXT(ctx, name)
}

// A domain whose name server answers nothing keeps no other back, and is
// given up.
func TestAgentEmail_LooksAtDomainsBesideOneThatDoesNotAnswer(t *testing.T) {
	w := newEmailWorld(t)
	silent := w.connect(w.a, "silent.example")
	w.now = w.now.Add(time.Second)
	other := w.connect(w.a, "other.example")
	w.domains.See(other.Name)
	w.dns.write(other)
	service := agentemail.NewService(w.store, w.domains, hanging{w.dns, silent.Name},
		agentemail.Config{MaxPending: 5}, func() time.Time { return w.now })
	swept := make(chan error, 1)
	go func() { swept <- service.Sweep(t.Context()) }()

	require.Eventually(t, func() bool { return w.state(other) == agentemail.StateConnected },
		5*time.Second, 50*time.Millisecond)
	select {
	case err := <-swept:
		require.Fail(t, "the silent one was not waited for", "%v", err)
	default:
	}
	select {
	case err := <-swept:
		require.NoError(t, err)
	case <-time.After(20 * time.Second):
		require.Fail(t, "the silent one was never given up")
	}
}

func TestAgentEmail_LooksAtWhatAnOrganizationHasBeforeWhatWaits(t *testing.T) {
	w := newEmailWorld(t)
	has := w.seenAndConnected(w.a, "agents.example")
	w.now = w.now.Add(time.Minute)
	waits := w.connect(w.b, "other.example")

	due, err := w.store.Due(t.Context(), w.now.Add(2*time.Hour), 2)

	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.Equal(t, []uuid.UUID{has.ID, waits.ID}, []uuid.UUID{due[0].ID, due[1].ID},
		"the waiting one is due the sooner")
}
