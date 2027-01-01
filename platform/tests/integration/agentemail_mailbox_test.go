package integration_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// addressWorld is an organization with a connected domain, a cluster's bot, a
// registered bot of owen's and a team rae is in.
type addressWorld struct {
	*emailWorld
	pool                          *pgxpool.Pool
	mail                          *agentemail.Recipients
	ada, owen, rae, sam           grn.GRN
	team, cluster, spare, private grn.GRN
	domain                        agentemail.Domain
}

func newAddressWorld(t *testing.T) *addressWorld {
	t.Helper()
	w := &addressWorld{emailWorld: newEmailWorld(t)}
	w.pool = w.emailWorld.pool
	w.mail = agentemail.NewRecipients(agentemailpg.NewMailboxes(w.pool, keySpace(t, w.pool)))
	member := func(name string) grn.GRN {
		g := mustGRN(t, "grn:root/iam/user/"+name)
		execSQL(t, w.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, $2, now(), now())`, g.String(), name)
		execSQL(t, w.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'owner', now())`, w.a.String(), g.String())
		return g
	}
	w.ada, w.owen, w.rae, w.sam = member("ada"), member("owen"), member("rae"), member("sam")
	w.team = mustGRN(t, "grn:acme/iam/group/support")
	execSQL(t, w.pool, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'Support', now(), now())`, w.team.String(), w.a.String())
	execSQL(t, w.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, w.team.String(), w.rae.String())
	w.cluster = mustGRN(t, "grn:acme/iam/bot/cluster")
	w.spare = mustGRN(t, "grn:acme/iam/bot/spare")
	execSQL(t, w.pool, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		SELECT g, $3, 'ready', 'unknown', now(), now() FROM unnest(ARRAY[$1, $2]) AS g`, w.cluster.String(), w.spare.String(), w.a.String())
	w.private = mustGRN(t, "grn:acme/iam/bot/private")
	execSQL(t, w.pool, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, w.private.String(), w.a.String(), w.owen.String())
	w.domain = w.connected("acme.example")
	return w
}

// connected is a domain the organization has proved, that receives.
func (w *addressWorld) connected(name string) agentemail.Domain {
	w.t.Helper()
	d := w.connect(w.a, name)
	w.dns.write(d)
	w.dns.mx[name] = "inbound.mail.test"
	w.domains.See(name)
	w.sweep(0)
	require.Equal(w.t, agentemail.StateConnected, w.state(d))
	return d
}

func (w *addressWorld) set(bot grn.GRN, r agentemail.Request) (agentemail.Settings, error) {
	if r.Value == "" {
		r.Value = agentemail.PolicyAsk
	}
	return w.mail.Configure(context.Background(), w.a, bot, r)
}

func (w *addressWorld) address(name string) *agentemail.Choice {
	return &agentemail.Choice{Name: name, Domain: w.domain.ID}
}

func (w *addressWorld) turnOn(bot grn.GRN, name string, readers ...grn.GRN) agentemail.Settings {
	w.t.Helper()
	got, err := w.set(bot, agentemail.Request{On: true, Address: w.address(name), Responsible: w.ada, Readers: readers})
	require.NoError(w.t, err)
	return got
}

func (w *addressWorld) mayRead(bot, person grn.GRN) bool {
	w.t.Helper()
	may, err := w.mail.MayReadAll(context.Background(), w.a, bot, []grn.GRN{person})
	require.NoError(w.t, err)
	return may
}

func TestAgentEmail_KeepsAnAddressSealedAndForOneBot(t *testing.T) {
	w := newAddressWorld(t)
	got := w.turnOn(w.cluster, "support", w.team)

	assert.True(t, got.On)
	assert.EqualValues(t, 1, got.Version)
	assert.Equal(t, w.ada, got.Responsible)
	assert.Equal(t, []grn.GRN{w.team}, got.Readers)
	require.Len(t, got.Addresses, 1)
	assert.Equal(t, "support@acme.example", got.Addresses[0].Address)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM email_addresses a, email_org_states s
		WHERE position('support'::bytea in a.name_sealed) > 0 OR octet_length(s.digest_key_sealed) < 33`))
	states, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Check(t.Context())
	require.NoError(t, err)
	opened := map[string]bool{}
	for _, state := range states {
		if state.Table == "email_addresses" || state.Table == "email_org_states" {
			opened[state.Table] = state.Unopened == 0
		}
	}
	assert.Equal(t, map[string]bool{"email_addresses": true, "email_org_states": true}, opened)

	// Off, and on again with no address named, it keeps the one it has.
	off, err := w.set(w.cluster, agentemail.Request{Version: 1})
	require.NoError(t, err)
	assert.Equal(t, got.Addresses, off.Addresses)
	assert.Empty(t, off.Readers)
	_, err = w.set(w.spare, agentemail.Request{On: true, Address: w.address("support"), Responsible: w.ada})
	assert.ErrorIs(t, err, agentemail.ErrAddressUsed)

	// The bot is gone, and its address is still nobody else's.
	execSQL(t, w.pool, `UPDATE email_address_holders SET held_until = now()`)
	_, err = w.set(w.spare, agentemail.Request{On: true, Address: w.address("support"), Responsible: w.ada})
	assert.ErrorIs(t, err, agentemail.ErrAddressUsed)
}

func TestAgentEmail_GivesAnAddressAgainOnceItsDomainIsConnectedAgain(t *testing.T) {
	w := newAddressWorld(t)
	first := w.turnOn(w.cluster, "support")
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, w.domain.ID))

	w.domain = w.connected("acme.example")
	// The address is there again with nobody naming it.
	got, err := w.set(w.cluster, agentemail.Request{On: true, Version: 1})

	require.NoError(t, err)
	assert.Equal(t, first.Addresses, got.Addresses)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses WHERE domain_id = $1`, w.domain.ID))
}

func TestAgentEmail_IsReadByWhoAnswersAndItsReadersAlone(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support", w.team)

	assert.True(t, w.mayRead(w.cluster, w.ada), "who answers")
	assert.True(t, w.mayRead(w.cluster, w.rae), "in a team that reads")
	assert.False(t, w.mayRead(w.cluster, w.sam), "an owner of the organization")
	may, err := w.mail.MayReadAll(t.Context(), w.a, w.cluster, []grn.GRN{w.ada, w.sam})
	require.NoError(t, err)
	assert.False(t, may, "one who asked may not")
	may, err = w.mail.MayReadAll(t.Context(), w.a, w.cluster, nil)
	require.NoError(t, err)
	assert.False(t, may, "nobody asked")

}

func TestAgentEmail_ARegisteredBotsOwnerAnswersForItUntilTheRegistrationEnds(t *testing.T) {
	w := newAddressWorld(t)
	_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review"), Responsible: w.ada})
	assert.ErrorIs(t, err, agentemail.ErrResponsible)
	got, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review"), Readers: []grn.GRN{w.rae}})
	require.NoError(t, err)
	assert.Equal(t, w.owen, got.Responsible)
	assert.True(t, w.mayRead(w.private, w.owen))
	assert.False(t, w.mayRead(w.private, w.ada))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_answerers`))

	execSQL(t, w.pool, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, w.private.String())

	assert.False(t, w.mayRead(w.private, w.owen))
	assert.False(t, w.mayRead(w.private, w.rae))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses`), "the email is kept")
	_, err = w.set(w.private, agentemail.Request{Version: 1})
	assert.ErrorIs(t, err, agentemail.ErrRegistrationEnded)
}

func TestAgentEmail_KeepsTheEmailOfABotWhoseOwnerLeaves(t *testing.T) {
	w := newAddressWorld(t)
	_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review"), Readers: []grn.GRN{w.rae}})
	require.NoError(t, err)

	require.NoError(t, orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)).RemoveMember(t.Context(), w.a, w.owen, ""))

	assert.False(t, w.mayRead(w.private, w.rae))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses`), "the email is kept")
	_, err = w.set(w.private, agentemail.Request{Version: 1})
	assert.ErrorIs(t, err, agentemail.ErrRegistrationEnded)
}

func TestAgentEmail_KeepsTheEmailOfABotWhoseOwnersAccountGoes(t *testing.T) {
	w := newAddressWorld(t)
	_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review"), Readers: []grn.GRN{w.rae}})
	require.NoError(t, err)

	// The registration goes with the account, never having ended.
	execSQL(t, w.pool, `DELETE FROM registered_bots WHERE grn = $1`, w.private.String())

	assert.False(t, w.mayRead(w.private, w.rae))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses`), "the email is kept")
	_, err = w.set(w.private, agentemail.Request{Version: 1})
	assert.ErrorIs(t, err, agentemail.ErrRegistrationEnded)
}

func TestAgentEmail_TakesOffWhoLeavesOrIsSuspended(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support", w.rae, w.sam, w.team)

	require.NoError(t, orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)).RemoveMember(t.Context(), w.a, w.ada, ""))
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.sam.String())
	execSQL(t, w.pool, `DELETE FROM groups WHERE grn = $1`, w.team.String())

	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_answerers`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_readers`), "rae stays, by name")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses`), "the email is kept")
	// Somebody has to be named before it is turned on again.
	_, err := w.set(w.cluster, agentemail.Request{On: true, Version: 1})
	assert.ErrorIs(t, err, agentemail.ErrResponsible)
}

func TestAgentEmail_RefusesWhatCanHaveNoEmailAndWhoIsNoMember(t *testing.T) {
	w := newAddressWorld(t)
	request := agentemail.Request{On: true, Address: w.address("support"), Responsible: w.ada}

	_, err := w.set(mustGRN(t, "grn:acme/iam/bot/unknown"), request)
	assert.ErrorIs(t, err, agentemail.ErrNoBot)
	_, err = w.set(mustGRN(t, "grn:globex/iam/bot/cluster"), request)
	assert.ErrorIs(t, err, agentemail.ErrNoBot)
	stranger := request
	stranger.Readers = []grn.GRN{mustGRN(t, "grn:root/iam/user/stranger")}
	_, err = w.set(w.cluster, stranger)
	assert.ErrorIs(t, err, agentemail.ErrReader)
	pending := request
	pending.Address = &agentemail.Choice{Name: "support", Domain: w.connect(w.a, "pending.example").ID}
	_, err = w.set(w.cluster, pending)
	assert.ErrorIs(t, err, agentemail.ErrDomainState)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM email_settings`), "nothing is written")
}

func TestAgentEmail_GoesWithItsOrganization(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support", w.rae)

	require.NoError(t, deleteOrg(t.Context(), orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)), w.a))

	for _, table := range []string{"email_org_states", "email_addresses", "email_address_holders", "email_settings", "email_readers", "bot_answerers"} {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), table)
	}
}
