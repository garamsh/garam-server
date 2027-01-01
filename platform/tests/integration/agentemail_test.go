package integration_test

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// dns is what stands in the DNS, by a record's name; a name that is
// not there is answered as such.
type dns struct {
	mu     sync.Mutex
	txt    map[string][]string
	cnames map[string]string
	mx     map[string]string
}

var notFound = &net.DNSError{Err: "no such host", IsNotFound: true}

func (d *dns) LookupTXT(_ context.Context, name string) ([]string, error) {
	name, absolute := strings.CutSuffix(name, ".")
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.txt[name]; ok && absolute {
		return v, nil
	}
	return nil, notFound
}

func (d *dns) LookupCNAME(_ context.Context, name string) (string, error) {
	name, absolute := strings.CutSuffix(name, ".")
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.cnames[name]; ok && absolute {
		return v + ".", nil
	}
	return "", notFound
}

func (d *dns) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	name, absolute := strings.CutSuffix(name, ".")
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.mx[name]; ok && absolute {
		return []*net.MX{{Host: v + "."}}, nil
	}
	return nil, notFound
}

// write puts a domain's records where its owner would.
func (d *dns) write(domain agentemail.Domain) {
	d.mu.Lock()
	defer d.mu.Unlock()
	proof := domain.ProofRecord()
	d.txt[proof.Name] = append(d.txt[proof.Name], proof.Value)
	for _, r := range domain.Records.Signing {
		d.cnames[r.Name] = r.Value
	}
}

// emailWorld is two organizations and a service that looks by a clock
// the test moves.
type emailWorld struct {
	t       *testing.T
	pool    *pgxpool.Pool
	store   *agentemailpg.Store
	service *agentemail.Service
	domains *memory.Domains
	dns     *dns
	now     time.Time
	a, b    grn.GRN
}

func newEmailWorld(t *testing.T) *emailWorld {
	t.Helper()
	w := &emailWorld{
		t: t, pool: pool(t), domains: memory.New(), now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		dns: &dns{txt: map[string][]string{}, cnames: map[string]string{}, mx: map[string]string{}},
		a:   orgRootGRN("acme"), b: orgRootGRN("globex"),
	}
	createOrgs(t, w.pool, "acme", "globex")
	w.store = agentemailpg.New(w.pool)
	w.service = agentemail.NewService(w.store, w.domains, w.dns,
		agentemail.Config{Own: "garam.test", MaxPending: 5}, func() time.Time { return w.now })
	return w
}

// by is the person who connects for an organization.
func by(org grn.GRN) grn.GRN { return grn.New("", "iam:user", org.Identifier+"-admin") }

// over answers a service over another mail service, by the same clock.
func (w *emailWorld) over(domains agentemail.Domains) *agentemail.Service {
	return agentemail.NewService(w.store, domains, w.dns,
		agentemail.Config{Own: "garam.test", MaxPending: 100}, func() time.Time { return w.now })
}

func (w *emailWorld) connect(org grn.GRN, name string) agentemail.Domain {
	w.t.Helper()
	d, err := w.service.Connect(w.t.Context(), org, by(org), name, true)
	require.NoError(w.t, err)
	return d
}

// sweep looks at what is due after d more.
func (w *emailWorld) sweep(d time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(d)
	require.NoError(w.t, w.service.Sweep(w.t.Context()))
}

func (w *emailWorld) state(d agentemail.Domain) agentemail.State {
	w.t.Helper()
	got, err := w.store.Get(w.t.Context(), d.Org, d.ID)
	require.NoError(w.t, err)
	return got.State
}

func TestAgentEmail_ConnectsByItsOwnLookAndTheServicesSight(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "Agents.Acme.example")
	assert.Equal(t, "agents.acme.example", d.Name)

	w.domains.See(d.Name)
	w.sweep(0)
	assert.Equal(t, agentemail.StatePending, w.state(d), "the service alone connects nothing")

	w.dns.write(d)
	w.sweep(5 * time.Minute)
	assert.Equal(t, agentemail.StateConnected, w.state(d))
}

func TestAgentEmail_RefusesANameWhoseEmailGoesElsewhere(t *testing.T) {
	w := newEmailWorld(t)
	w.dns.mx["acme.example"] = "mx.other.test"
	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "acme.example", true)
	require.ErrorIs(t, err, agentemail.ErrInUse)
	assert.False(t, w.domains.Has("acme.example"), "taken off the service again")

	d, err := w.service.Connect(t.Context(), w.a, by(w.a), "acme.example", false)
	require.NoError(t, err, "for sending alone it is taken")
	assert.Empty(t, d.Records.Receiving)
}

func TestAgentEmail_LimitsAnOrganizationsPendingRows(t *testing.T) {
	w := newEmailWorld(t)
	for _, name := range []string{"one.example", "two.example", "three.example"} {
		w.connect(w.a, name)
	}
	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "four.example", true)
	require.ErrorIs(t, err, agentemail.ErrLimit)
	assert.False(t, w.domains.Has("four.example"))
	w.connect(w.b, "four.example")
	w.connect(w.b, "five.example")
	_, err = w.service.Connect(t.Context(), w.b, by(w.b), "six.example", true)
	require.ErrorIs(t, err, agentemail.ErrLimit, "the deployment's room for pending ones")
}

func TestAgentEmail_GivesANameOnToAnotherOrganizationAtASecondLook(t *testing.T) {
	w := newEmailWorld(t)
	first := w.connect(w.a, "agents.example")
	w.domains.See(first.Name)
	w.dns.write(first)
	w.sweep(0)
	require.Equal(t, agentemail.StateConnected, w.state(first))

	second := w.connect(w.b, "agents.example")
	w.dns.write(second)
	w.sweep(time.Minute)
	assert.Equal(t, agentemail.StatePending, w.state(second), "with both values the first keeps the name")
	assert.Equal(t, agentemail.StateConnected, w.state(first))

	w.dns.txt[first.ProofRecord().Name] = []string{second.ProofRecord().Value}
	w.sweep(time.Hour)
	assert.Equal(t, agentemail.StateStopped, w.state(first))
	assert.Equal(t, agentemail.StatePending, w.state(second))

	w.sweep(10 * time.Minute)
	assert.Equal(t, agentemail.StateEnded, w.state(first))
	assert.Equal(t, agentemail.StateConnected, w.state(second))
	assert.True(t, w.domains.Has("agents.example"), "the name is still somebody's")
}

func TestAgentEmail_TwoReplicasApplyOneLook(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")
	found := agentemail.Finding{Value: agentemail.Present, Signing: agentemail.Present, Seen: true}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			_, err := w.store.Apply(context.Background(), d.ID, d.LookedAt, found, w.now)
			assert.NoError(t, err)
		})
	}
	wg.Wait()

	got, err := w.store.Get(t.Context(), w.a, d.ID)
	require.NoError(t, err)
	require.Len(t, got.Changes, 2, "pending, then connected once")
	later, err := w.store.Apply(t.Context(), d.ID, d.LookedAt,
		agentemail.Finding{Value: agentemail.Absent}, w.now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, agentemail.StateConnected, later.State, "a finding older than the last look changes nothing")
}

func TestAgentEmail_TakesAPersonsLookOnceAMinute(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")

	_, err := w.service.Press(t.Context(), w.b, d.ID)
	require.ErrorIs(t, err, agentemail.ErrNotFound, "another organization's")
	_, err = w.service.Press(t.Context(), w.a, d.ID)
	require.NoError(t, err)
	w.now = w.now.Add(59 * time.Second)
	_, err = w.service.Press(t.Context(), w.a, d.ID)
	require.ErrorIs(t, err, agentemail.ErrLookedRecently)
	w.now = w.now.Add(time.Second)
	_, err = w.service.Press(t.Context(), w.a, d.ID)
	require.NoError(t, err)
}

func TestAgentEmail_TakesANameOffTheServiceWhenNobodyHasIt(t *testing.T) {
	w := newEmailWorld(t)
	first, second := w.connect(w.a, "agents.example"), w.connect(w.b, "agents.example")

	require.ErrorIs(t, w.service.Disconnect(t.Context(), w.b, first.ID), agentemail.ErrNotFound)
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, first.ID))
	assert.True(t, w.domains.Has("agents.example"), "another row of the name is not ended")

	require.NoError(t, deleteOrg(t.Context(), orgpg.New(w.pool), w.b))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_domains WHERE id = $1 AND state = 'ended'`, second.ID),
		"a deleted organization's domains end")
	w.sweep(0)
	assert.False(t, w.domains.Has("agents.example"))
}

func TestAgentEmail_LeavesAtTheServiceANameItDidNotPutThere(t *testing.T) {
	w := newEmailWorld(t)
	w.domains.Put("agents.example")
	d := w.connect(w.a, "agents.example")
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, d.ID))
	assert.True(t, w.domains.Has("agents.example"))
}

func TestAgentEmail_TakesOffTheServiceANameWhoseRowWasNotWritten(t *testing.T) {
	w := newEmailWorld(t)
	execSQL(t, w.pool, `CREATE FUNCTION refuse_a_domain() RETURNS trigger LANGUAGE plpgsql
		AS $$ BEGIN RAISE EXCEPTION 'no row'; END $$;
		CREATE TRIGGER refuse_a_domain BEFORE INSERT ON email_domains
		FOR EACH ROW EXECUTE FUNCTION refuse_a_domain()`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP FUNCTION refuse_a_domain() CASCADE`) })

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", false)

	require.ErrorContains(t, err, "no row")
	assert.False(t, w.domains.Has("agents.example"))
}

func TestAgentEmail_DiscardsNoNameARowHolds(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")

	err := w.store.Release(t.Context(), d.Name, w.now, func(context.Context) error {
		t.Error("the name was taken off")
		return nil
	})

	require.NoError(t, err)
}

func TestAgentEmail_ADomainIsACompanysOnceShownAndWhileItHasIt(t *testing.T) {
	w := newEmailWorld(t)
	ctx := context.Background()
	d := w.connect(w.a, "mail.example.com")
	is := func() bool {
		theirs, err := w.store.CompanysDomain(ctx, "mail.example.com")
		require.NoError(t, err)
		return theirs
	}
	assert.False(t, is(), "one that only asked")
	for _, state := range []string{"connected", "doubted", "stopped"} {
		execSQL(t, w.pool, `UPDATE email_domains SET state = $2 WHERE id = $1`, d.ID, state)
		assert.True(t, is(), state)
	}
	execSQL(t, w.pool, `UPDATE email_domains SET org_gone = true WHERE id = $1`, d.ID)
	assert.False(t, is(), "a former organization's")
}
