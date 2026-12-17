package integration_test

import (
	"context"
	"crypto/md5"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
)

// supervisorSeed names what one registration of a supervisor is made
// of, in the organization acme or globex.
type supervisorSeed struct {
	org        string // the organization's slug
	bot        string // the bot's slug
	supervisor string // the supervisor's slug
	// former names the bot as it was before the bot rename
	// (ADR-0203), for a schema older than 000100, and its tables as
	// they were before 000143.
	former bool
}

func (s supervisorSeed) orgGRN() string { return "grn:root/iam/org/" + s.org }
func (s supervisorSeed) botGRN() string {
	if s.former {
		return "grn:" + s.org + "/iam/agent/" + s.bot
	}
	return "grn:" + s.org + "/iam/bot/" + s.bot
}

// name is a table or column as the seed's schema names it: before
// 000143 the bot's tables and columns said agent.
func (s supervisorSeed) name(n string) string {
	if s.former {
		return strings.Replace(n, "bot", "agent", 1)
	}
	return n
}

func (s supervisorSeed) supervisorGRN() string {
	return "grn:" + s.org + "/iam/supervisor/" + s.supervisor
}

// botSQL writes the organization (once) and the bot with the row
// its executions hang from, in the schema prefix names ("" for the
// shared one).
func (s supervisorSeed) botSQL(prefix string) []string {
	return []string{
		`INSERT INTO ` + prefix + `orgs (grn, name, created_at, updated_at)
			VALUES ('` + s.orgGRN() + `', '` + s.org + `', now(), now()) ON CONFLICT DO NOTHING`,
		`INSERT INTO ` + prefix + s.name("bots") + ` (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
			VALUES ('` + s.botGRN() + `', '` + s.orgGRN() + `', 'ready', 'unknown', now(), now())`,
		`INSERT INTO ` + prefix + s.name("bot_executions") + ` (` + s.name("bot_grn") + `, updated_at) VALUES ('` + s.botGRN() + `', now())`,
	}
}

// registrationSQL writes the approval and the registration of the
// supervisor for the bot, as enrolling a standalone host does, with
// no assignment.
func (s supervisorSeed) registrationSQL(prefix string) []string {
	sum := md5.Sum([]byte(s.supervisorGRN()))
	id := fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
	return []string{
		`INSERT INTO ` + prefix + s.name("bot_enrollments") + ` (id, org_grn, ` + s.name("bot_grn") + `, supervisor_grn, host_name, request_id,
				approved_by, secret_sha256, expires_at, created_at)
			VALUES ('` + id + `', '` + s.orgGRN() + `', '` + s.botGRN() + `', '` + s.supervisorGRN() + `', 'laptop',
				'req-` + s.supervisor + `', 'grn:` + s.org + `/iam/user/lee', sha256('` + s.supervisor + `'::bytea),
				now() + interval '1 hour', now())`,
		`INSERT INTO ` + prefix + s.name("bot_supervisors") + ` (grn, ` + s.name("bot_grn") + `, enrollment_id, host_name, registered_at)
			VALUES ('` + s.supervisorGRN() + `', '` + s.botGRN() + `', '` + id + `', 'laptop', now())`,
	}
}

// assignSQL gives the bot to the assignee.
func (s supervisorSeed) assignSQL(prefix, assignee string) string {
	return `INSERT INTO ` + prefix + s.name("bot_assignments") + ` (` + s.name("bot_grn") + `, assignee_grn, epoch, created_at, updated_at)
		VALUES ('` + s.botGRN() + `', '` + assignee + `', 1, now(), now())`
}

func (s supervisorSeed) exec(t *testing.T, p *pgxpool.Pool, queries ...string) {
	t.Helper()
	for _, q := range queries {
		execSQL(t, p, q)
	}
}

// supervisorMark and botMark are the outbox keys of the entities.
func supervisorMark(grn string) string { return "Iam::Supervisor " + grn }
func botMark(grn string) string        { return "Iam::Bot " + grn }

// readBotOf is the bot policy_entity_state says a supervisor
// holds, and whether the state has a row at all.
func readSupervisorState(t *testing.T, p *pgxpool.Pool, id string) (state *entityState, bot *string) {
	t.Helper()
	var org, members *string
	var types, ids []string
	err := p.QueryRow(context.Background(),
		`SELECT org, members, parent_types, parent_ids, bot FROM policy_entity_state('Iam::Supervisor', $1)`, id).
		Scan(&org, &members, &types, &ids, &bot)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	require.NoError(t, err)
	state = &entityState{org: org, members: members}
	for i := range types {
		state.parents = append(state.parents, types[i]+" "+ids[i])
	}
	return state, bot
}

// TestPolicyOutbox_ARegistrationAndItsAssignmentMarkTheirSupervisor
// holds each write that starts, moves or ends a registration, or moves
// the bot it holds, against the whole set of marks it leaves. Before
// every write the outbox holds a mark of an unrelated entity, which a
// write must leave alone, and a registration of another organization
// is written beside, whose supervisor no write here may mark.
func TestPolicyOutbox_ARegistrationAndItsAssignmentMarkTheirSupervisor(t *testing.T) {
	p := pool(t)
	startFeed(t, p)
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	b := supervisorSeed{org: "acme", bot: "a2", supervisor: "s2"}
	other := supervisorSeed{org: "globex", bot: "g1", supervisor: "gs1"}
	operatorGRN := "grn:acme/iam/operator/op1"
	unrelated := "Iam::User grn:acme/iam/user/lee"
	a.exec(t, p, a.botSQL("")...)
	b.exec(t, p, b.botSQL("")...)
	other.exec(t, p, other.botSQL("")...)
	other.exec(t, p, other.registrationSQL("")...)
	other.exec(t, p, other.assignSQL("", other.supervisorGRN()))

	steps := []struct {
		name string
		do   func()
		want []string
	}{
		{"a registration starts", func() { a.exec(t, p, a.registrationSQL("")...) },
			[]string{supervisorMark(a.supervisorGRN())}},
		{"the bot is assigned to it", func() { a.exec(t, p, a.assignSQL("", a.supervisorGRN())) },
			[]string{supervisorMark(a.supervisorGRN())}},
		{"a write of another column of the registration",
			func() {
				execSQL(t, p, `UPDATE bot_supervisors SET host_name = 'renamed' WHERE grn = $1`, a.supervisorGRN())
			},
			nil},
		{"the bot is moved to an operator, which loses it its bot",
			func() {
				execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $1, epoch = 2 WHERE bot_grn = $2`, operatorGRN, a.botGRN())
			},
			[]string{supervisorMark(a.supervisorGRN())}},
		{"the bot is moved onto another supervisor",
			func() {
				b.exec(t, p, b.registrationSQL("")...)
				execSQL(t, p, `DELETE FROM policy_outbox WHERE entity_type = 'Iam::Supervisor'`)
				execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $1, epoch = 3 WHERE bot_grn = $2`, b.supervisorGRN(), a.botGRN())
			},
			[]string{supervisorMark(b.supervisorGRN())}},
		{"the bot is moved between two supervisors",
			func() {
				execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $1, epoch = 4 WHERE bot_grn = $2`, a.supervisorGRN(), a.botGRN())
			},
			[]string{supervisorMark(a.supervisorGRN()), supervisorMark(b.supervisorGRN())}},
		{"the registration ends",
			func() {
				execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now() WHERE grn = $1`, a.supervisorGRN())
			},
			[]string{supervisorMark(a.supervisorGRN())}},
		{"the bot is deleted, which takes the registration and the assignment",
			func() { execSQL(t, p, `DELETE FROM bots WHERE grn = $1`, a.botGRN()) },
			[]string{botMark(a.botGRN()), supervisorMark(a.supervisorGRN())}},
		{"a bot that holds no assignment is deleted with its registration",
			func() { execSQL(t, p, `DELETE FROM bots WHERE grn = $1`, b.botGRN()) },
			[]string{botMark(b.botGRN()), supervisorMark(b.supervisorGRN())}},
	}
	for _, step := range steps {
		execSQL(t, p, `DELETE FROM policy_outbox`)
		execSQL(t, p, `SELECT policy_outbox_mark('Iam::User', 'grn:acme/iam/user/lee')`)

		step.do()

		want := append([]string{unrelated}, step.want...)
		assert.ElementsMatch(t, want, markKeys(outboxMarks(t, p)), step.name)
	}
}

// TestPolicyOutbox_AFeedThatIsOffMarksNoSupervisor is the control for
// the marks above: the same writes with the feed off leave the outbox
// empty, so the marks are the triggers' and not another's.
func TestPolicyOutbox_AFeedThatIsOffMarksNoSupervisor(t *testing.T) {
	p := pool(t)
	require.False(t, feedEnabled(t, p))
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	a.exec(t, p, a.botSQL("")...)
	a.exec(t, p, a.registrationSQL("")...)
	a.exec(t, p, a.assignSQL("", a.supervisorGRN()))
	execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now()`)

	assert.Empty(t, outboxMarks(t, p))
}

// TestPolicyEntityState_ASupervisorHoldsTheBotItsAssignmentNames
// holds the state of a supervisor against the cases where a wrong
// reading differs from the right one: a bot whose assignment names
// another supervisor or an operator, a registration that ended, and a
// second organization whose supervisor must sit under its own
// organization's parents.
func TestPolicyEntityState_ASupervisorHoldsTheBotItsAssignmentNames(t *testing.T) {
	p := pool(t)
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	b := supervisorSeed{org: "acme", bot: "a2", supervisor: "s2"}
	g := supervisorSeed{org: "globex", bot: "g1", supervisor: "gs1"}
	for _, s := range []supervisorSeed{a, b, g} {
		s.exec(t, p, s.botSQL("")...)
		s.exec(t, p, s.registrationSQL("")...)
	}
	parentsOf := func(s supervisorSeed) []string {
		return []string{"Iam::Org " + s.orgGRN(), "Iam::OrgMembers " + s.orgGRN()}
	}

	state, bot := readSupervisorState(t, p, a.supervisorGRN())
	require.NotNil(t, state)
	assert.Equal(t, entityState{org: ptr(a.orgGRN()), parents: parentsOf(a)}, *state,
		"a supervisor sits in its org and among its members, as a bot does")
	assert.Nil(t, bot, "a registration alone holds no bot: the assignment says what holds it")

	a.exec(t, p, a.assignSQL("", b.supervisorGRN()))
	_, bot = readSupervisorState(t, p, a.supervisorGRN())
	assert.Nil(t, bot, "a bot assigned to another supervisor is not held by this one")
	_, bot = readSupervisorState(t, p, b.supervisorGRN())
	assert.Nil(t, bot, "and the other holds the bot its own registration names, which is another")

	execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $1 WHERE bot_grn = $2`, a.supervisorGRN(), a.botGRN())
	_, bot = readSupervisorState(t, p, a.supervisorGRN())
	require.NotNil(t, bot)
	assert.Equal(t, a.botGRN(), *bot, "assigned to it, the bot it registered")

	g.exec(t, p, g.assignSQL("", g.supervisorGRN()))
	state, bot = readSupervisorState(t, p, g.supervisorGRN())
	require.NotNil(t, state)
	assert.Equal(t, entityState{org: ptr(g.orgGRN()), parents: parentsOf(g)}, *state,
		"a second organization's supervisor sits under its own parents")
	require.NotNil(t, bot)
	assert.Equal(t, g.botGRN(), *bot)
	state, _ = readSupervisorState(t, p, a.supervisorGRN())
	assert.Equal(t, entityState{org: ptr(a.orgGRN()), parents: parentsOf(a)}, *state, "and the first is unmoved")

	execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = 'grn:acme/iam/operator/op1' WHERE bot_grn = $1`, a.botGRN())
	_, bot = readSupervisorState(t, p, a.supervisorGRN())
	assert.Nil(t, bot, "a bot held by an operator is not held by its former supervisor")

	execSQL(t, p, `UPDATE bot_assignments SET assignee_grn = $1 WHERE bot_grn = $2`, a.supervisorGRN(), a.botGRN())
	execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now() WHERE grn = $1`, a.supervisorGRN())
	state, bot = readSupervisorState(t, p, a.supervisorGRN())
	assert.Nil(t, state, "an ended registration has no state")
	assert.Nil(t, bot)

	state, _ = readSupervisorState(t, p, "grn:acme/iam/supervisor/absent")
	assert.Nil(t, state, "nor does one the table never held")

	var held *string
	require.NoError(t, p.QueryRow(context.Background(),
		`SELECT bot FROM policy_entity_state('Iam::Bot', $1)`, g.botGRN()).Scan(&held))
	assert.Nil(t, held, "a bot holds none: the column is a supervisor's alone")
}

// TestPolicyDelivery_ASupervisorIsDeliveredWithItsBotAndItsEndAsADelete
// reads what the service is sent, whole: the entity's org, its
// parents and its bot, for a supervisor that holds a bot, one that
// holds none and one of another organization, in one pass beside a
// mark of an unrelated entity; then the end of a registration.
func TestPolicyDelivery_ASupervisorIsDeliveredWithItsBotAndItsEndAsADelete(t *testing.T) {
	p := pool(t)
	fake, key := newFake(t)
	d := newDeliverer(t, p, fake, key)
	startFeed(t, p)
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	idle := supervisorSeed{org: "acme", bot: "a2", supervisor: "s2"}
	g := supervisorSeed{org: "globex", bot: "g1", supervisor: "gs1"}
	for _, s := range []supervisorSeed{a, idle, g} {
		s.exec(t, p, s.botSQL("")...)
		s.exec(t, p, s.registrationSQL("")...)
	}
	a.exec(t, p, a.assignSQL("", a.supervisorGRN()))
	g.exec(t, p, g.assignSQL("", g.supervisorGRN()))
	idle.exec(t, p, idle.assignSQL("", "grn:acme/iam/operator/op1"))
	_, err := d.pass(t)
	require.NoError(t, err)
	require.Empty(t, outboxMarks(t, p))

	type delivered struct {
		org, members, bot string
		parents           []string
	}
	read := func(sv supervisorSeed) (*delivered, bool) {
		var out *delivered
		var deleted bool
		for _, req := range fake.received() {
			c, ok := changesByEntity(req)[supervisorMark(sv.supervisorGRN())]
			if !ok {
				continue
			}
			deleted = c.GetDelete() != nil
			out = &delivered{
				org:     c.GetUpsert().GetOrg().GetType() + " " + c.GetUpsert().GetOrg().GetId(),
				members: c.GetUpsert().GetMembers().GetId(), parents: parentKeys(c),
			}
			if ag := c.GetUpsert().GetBot(); ag != nil {
				out.bot = ag.GetType() + " " + ag.GetId()
			}
		}
		return out, deleted
	}

	got, _ := read(a)
	require.NotNil(t, got, "the service was sent the supervisor")
	assert.Equal(t, delivered{org: "Iam::Org " + a.orgGRN(),
		parents: []string{"Iam::Org " + a.orgGRN(), "Iam::OrgMembers " + a.orgGRN()},
		bot:     "Iam::Bot " + a.botGRN()}, *got)
	got, _ = read(idle)
	require.NotNil(t, got)
	assert.Equal(t, delivered{org: "Iam::Org " + idle.orgGRN(),
		parents: []string{"Iam::Org " + idle.orgGRN(), "Iam::OrgMembers " + idle.orgGRN()}}, *got,
		"a supervisor whose bot an operator holds is sent with no bot")
	got, _ = read(g)
	require.NotNil(t, got)
	assert.Equal(t, delivered{org: "Iam::Org " + g.orgGRN(),
		parents: []string{"Iam::Org " + g.orgGRN(), "Iam::OrgMembers " + g.orgGRN()},
		bot:     "Iam::Bot " + g.botGRN()}, *got, "another organization's, under its own")

	execSQL(t, p, `SELECT policy_outbox_mark('Iam::User', 'grn:acme/iam/user/lee')`)
	execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now() WHERE grn = $1`, a.supervisorGRN())
	before := len(fake.received())
	_, err = d.pass(t)
	require.NoError(t, err)
	require.Greater(t, len(fake.received()), before)
	_, deleted := read(a)
	assert.True(t, deleted, "an ended registration is deleted from the service")
	got, deleted = read(g)
	assert.False(t, deleted, "and the other organization's supervisor is not")
	assert.Equal(t, "Iam::Bot "+g.botGRN(), got.bot)
	assert.Empty(t, outboxMarks(t, p))
}

// TestPolicyFeedStart_MarksEveryRegistrationEndedOrNot holds that
// start marks each registration, an ended one included (it is delivered
// as a delete), and that those marks are the ones the triggers raise
// for the same state built with the feed on, so the backfill and the
// triggers do not drift apart.
func TestPolicyFeedStart_MarksEveryRegistrationEndedOrNot(t *testing.T) {
	p := pool(t)
	build := func() {
		a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
		ended := supervisorSeed{org: "acme", bot: "a2", supervisor: "s2"}
		g := supervisorSeed{org: "globex", bot: "g1", supervisor: "gs1"}
		for _, s := range []supervisorSeed{a, ended, g} {
			s.exec(t, p, s.botSQL("")...)
			s.exec(t, p, s.registrationSQL("")...)
		}
		a.exec(t, p, a.assignSQL("", a.supervisorGRN()))
		execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now() WHERE grn = $1`, ended.supervisorGRN())
	}
	build()
	require.Empty(t, outboxMarks(t, p), "the seed ran with the feed off")

	startFeed(t, p)

	var got []string
	for _, k := range markKeys(outboxMarks(t, p)) {
		if len(k) > len("Iam::Supervisor ") && k[:len("Iam::Supervisor ")] == "Iam::Supervisor " {
			got = append(got, k)
		}
	}
	want := []string{
		supervisorMark("grn:acme/iam/supervisor/s1"), supervisorMark("grn:acme/iam/supervisor/s2"),
		supervisorMark("grn:globex/iam/supervisor/gs1"),
	}
	assert.Equal(t, want, got, "a registration that ended is marked too")

	execSQL(t, p, `DELETE FROM orgs`)
	execSQL(t, p, `DELETE FROM policy_outbox`)
	build()
	got = nil
	for k := range outboxMarks(t, p) {
		if len(k) > len("Iam::Supervisor ") && k[:len("Iam::Supervisor ")] == "Iam::Supervisor " {
			got = append(got, k)
		}
	}
	assert.Subset(t, got, want, "the triggers mark each the backfill does")
}

// TestPolicyFeedStart_DeletesTheSupervisorOfARegistrationEndedWhileOff
// holds that a registration ended while the feed was off is delivered
// as a delete once the feed is started, so the service does not keep
// the supervisor with the bot it held.
func TestPolicyFeedStart_DeletesTheSupervisorOfARegistrationEndedWhileOff(t *testing.T) {
	p := pool(t)
	fake, key := newFake(t)
	d := newDeliverer(t, p, fake, key)
	startFeed(t, p)
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	a.exec(t, p, a.botSQL("")...)
	a.exec(t, p, a.registrationSQL("")...)
	a.exec(t, p, a.assignSQL("", a.supervisorGRN()))
	_, err := d.pass(t)
	require.NoError(t, err)
	mark := supervisorMark(a.supervisorGRN())
	var held bool
	for _, req := range fake.received() {
		if c, ok := changesByEntity(req)[mark]; ok {
			held = c.GetUpsert().GetBot().GetId() == a.botGRN()
		}
	}
	require.True(t, held, "the service holds the supervisor with its bot")

	_, err = policyfeedpg.New(p).Stop(context.Background())
	require.NoError(t, err)
	execSQL(t, p, `UPDATE bot_supervisors SET ended_at = now() WHERE grn = $1`, a.supervisorGRN())
	require.Empty(t, outboxMarks(t, p), "the feed is off and marks nothing")
	startFeed(t, p)
	before := len(fake.received())
	_, err = d.pass(t)
	require.NoError(t, err)

	var deleted bool
	for _, req := range fake.received()[before:] {
		if c, ok := changesByEntity(req)[mark]; ok {
			deleted = c.GetDelete() != nil
		}
	}
	assert.True(t, deleted, "the fake received the delete")
}

// TestPolicyFeedStart_WaitsOutAWriterOfARegistrationThatReadTheFeedAsOff
// holds that start takes bot_supervisors and bot_assignments with
// the other source tables: a registration or an assignment in flight
// when the feed is switched on is committed before the backfill reads.
func TestPolicyFeedStart_WaitsOutAWriterOfARegistrationThatReadTheFeedAsOff(t *testing.T) {
	a := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1"}
	writers := map[string]func(t *testing.T, tx pgx.Tx){
		"a registration": func(t *testing.T, tx pgx.Tx) {
			for _, q := range a.registrationSQL("") {
				_, err := tx.Exec(context.Background(), q)
				require.NoError(t, err)
			}
		},
		"an assignment": func(t *testing.T, tx pgx.Tx) {
			_, err := tx.Exec(context.Background(), a.assignSQL("", a.supervisorGRN()))
			require.NoError(t, err)
		},
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			p := pool(t)
			ctx := context.Background()
			a.exec(t, p, a.botSQL("")...)
			if name == "an assignment" {
				a.exec(t, p, a.registrationSQL("")...)
			}
			t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })
			tx, err := p.Begin(ctx)
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback(ctx) })
			write(t, tx)

			started := make(chan error, 1)
			go func() {
				_, err := policyfeedpg.New(p).Start(ctx)
				started <- err
			}()
			require.Eventually(t, func() bool {
				var n int
				err := p.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
					WHERE wait_event_type = 'Lock' AND query LIKE 'LOCK TABLE%'`).Scan(&n)
				return err == nil && n == 1
			}, 10*time.Second, 20*time.Millisecond, "start waits on the writer")
			select {
			case err := <-started:
				require.Failf(t, "start returned while a writer held the table", "%v", err)
			default:
			}

			require.NoError(t, tx.Commit(ctx))
			require.NoError(t, <-started)
			assert.Contains(t, markKeys(outboxMarks(t, p)), supervisorMark(a.supervisorGRN()))
		})
	}
}

// TestMigration000080_MarksEverySupervisorThatStandsOfAFeedThatIsOn
// applies 000080 over registrations that exist: a feed that is on marks
// each registration, the one that ended included, one that is off
// marks none, and the way down removes the triggers, the marks of the
// kind and the kind itself.
func TestMigration000080_MarksEverySupervisorThatStandsOfAFeedThatIsOn(t *testing.T) {
	for _, on := range []bool{true, false} {
		name, schema := "a feed that is off", "migrate_000080_off"
		if on {
			name, schema = "a feed that is on", "migrate_000080_on"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			p := pool(t)
			m, err := migrate.New("file://"+migrationsDir(t), isolatedSchema(t, p, schema))
			require.NoError(t, err)
			t.Cleanup(func() { _, _ = m.Close() })
			require.NoError(t, m.Migrate(79))
			if on {
				execSQL(t, p, "UPDATE "+schema+".policy_feed SET enabled = true")
			}
			standing := supervisorSeed{org: "acme", bot: "a1", supervisor: "s1", former: true}
			ended := supervisorSeed{org: "acme", bot: "a2", supervisor: "s2", former: true}
			for _, s := range []supervisorSeed{standing, ended} {
				s.exec(t, p, s.botSQL(schema+".")...)
				s.exec(t, p, s.registrationSQL(schema+".")...)
			}
			execSQL(t, p, "UPDATE "+schema+".agent_supervisors SET ended_at = now() WHERE grn = '"+ended.supervisorGRN()+"'")
			execSQL(t, p, "DELETE FROM "+schema+".policy_outbox")
			require.NoError(t, m.Migrate(80))

			marked := func(sv supervisorSeed) int {
				return countRows(t, p, "SELECT count(*) FROM "+schema+".policy_outbox WHERE entity_type = 'Iam::Supervisor' AND entity_id = '"+sv.supervisorGRN()+"'")
			}
			want := 0
			if on {
				want = 1
			}
			assert.Equal(t, want, marked(standing), "a registration that stands")
			assert.Equal(t, want, marked(ended), "one that ended, to be deleted")

			_, err = p.Exec(ctx, "UPDATE "+schema+".agent_supervisors SET ended_at = now() WHERE grn = '"+standing.supervisorGRN()+"'")
			require.NoError(t, err)
			assert.Equal(t, want, marked(standing), "the trigger marks as the feed says")

			require.NoError(t, m.Migrate(79), "000080 rolls back")
			assert.Zero(t, countRows(t, p, "SELECT count(*) FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = '"+schema+"' AND t.tgname IN ('policy_outbox_agent_supervisors', 'policy_outbox_agent_assignments')"))
			assert.Zero(t, marked(standing), "the marks of the kind went with it")
			_, err = p.Exec(ctx, "INSERT INTO "+schema+".policy_outbox (entity_type, entity_id) VALUES ('Iam::Supervisor', 'x')")
			assert.Error(t, err, "and the kind is refused again")
		})
	}
}

// TestPolicyRaised_AnOrganizationDeleteRecordsTheSupervisorsItTakes
// holds that the recording of an organization's deletion (ADR-0165
// item 3) names the supervisor the cascade removes with its bot, for
// a registration holding its bot and one whose bot holds no
// assignment, and not the supervisor of another organization.
func TestPolicyRaised_AnOrganizationDeleteRecordsTheSupervisorsItTakes(t *testing.T) {
	p, _, _ := seedDelivered(t)
	holding := supervisorSeed{org: "acme", bot: "held", supervisor: "sv1"}
	away := supervisorSeed{org: "acme", bot: "away", supervisor: "sv2"}
	other := supervisorSeed{org: "globex", bot: "g1", supervisor: "gs1"}
	for _, s := range []supervisorSeed{holding, away, other} {
		s.exec(t, p, s.botSQL("")...)
		s.exec(t, p, s.registrationSQL("")...)
	}
	holding.exec(t, p, holding.assignSQL("", holding.supervisorGRN()))
	other.exec(t, p, other.assignSQL("", other.supervisorGRN()))
	ctx, raised := policyfeed.WithRaised(context.Background())

	require.NoError(t, orgpg.New(p).DeleteOrg(ctx, mustGRN(t, outboxOrg)))

	var recorded []string
	for _, e := range raised.Entities() {
		recorded = append(recorded, e.Type+" "+e.ID)
	}
	assert.Contains(t, recorded, supervisorMark(holding.supervisorGRN()))
	assert.Contains(t, recorded, supervisorMark(away.supervisorGRN()))
	assert.NotContains(t, recorded, supervisorMark(other.supervisorGRN()))
}
