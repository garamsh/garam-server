package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func createPerson(t *testing.T, s *userpg.Store, subject string) grn.GRN {
	t.Helper()
	g := grn.New(grn.RootOwner, user.ServiceType, subject)
	require.NoError(t, s.Create(context.Background(), user.New(g, subject)))
	return g
}

func declarePersonal(t *testing.T, s botrecord.Store, owner grn.GRN, name string) botrecord.PersonalBot {
	t.Helper()
	b, _, err := botrecord.DeclarePersonal(context.Background(), s, owner, botrecord.Declaration{Name: name})
	require.NoError(t, err)
	return b
}

// TestBotRecord_APersonsBotsAreTheirsAlone holds the personal record of
// ADR-0362 decision 1 at the store: a person's bot is read back with
// its owner, another person reads, switches and deletes none of it, a
// person holds botrecord.MaxPersonalBots, and a person who is deleted
// takes their bots with them.
func TestBotRecord_APersonsBotsAreTheirsAlone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	users := userpg.New(p)
	s := botrecordpg.New(p)
	ada, ben := createPerson(t, users, "ada"), createPerson(t, users, "ben")

	b := declarePersonal(t, s, ada, "Reviewer")
	assert.Equal(t, ada, b.Owner)
	got, err := s.GetPersonal(ctx, b.GRN)
	require.NoError(t, err)
	assert.Equal(t, ada, got.Owner)
	assert.Equal(t, "Reviewer", got.Name)
	assert.Nil(t, got.SwitchedOffAt)

	listed, err := s.ListPersonal(ctx, ben)
	require.NoError(t, err)
	assert.Empty(t, listed, "another person lists none of it")
	_, err = s.SwitchPersonal(ctx, ben, b.GRN, true)
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound, "another person switches none of it")
	assert.ErrorIs(t, s.DeletePersonal(ctx, ben, b.GRN, ""), botrecord.ErrBotNotFound, "nor deletes it")

	off, err := s.SwitchPersonal(ctx, ada, b.GRN, true)
	require.NoError(t, err)
	require.NotNil(t, off.SwitchedOffAt)
	again, err := s.SwitchPersonal(ctx, ada, b.GRN, true)
	require.NoError(t, err)
	assert.Equal(t, off.SwitchedOffAt.UTC(), again.SwitchedOffAt.UTC(), "a repeat keeps when it was first switched off")
	switched, err := s.SwitchedOff(ctx, grn.Org(grn.RootOwner), b.GRN)
	require.NoError(t, err)
	assert.True(t, switched)
	on, err := s.SwitchPersonal(ctx, ada, b.GRN, false)
	require.NoError(t, err)
	assert.Nil(t, on.SwitchedOffAt)
	switched, err = s.SwitchedOff(ctx, grn.Org(grn.RootOwner), b.GRN)
	require.NoError(t, err)
	assert.False(t, switched)

	for i := 1; i < botrecord.MaxPersonalBots; i++ {
		declarePersonal(t, s, ada, "bot "+strconv.Itoa(i))
	}
	_, _, err = botrecord.DeclarePersonal(ctx, s, ada, botrecord.Declaration{Name: "one more"})
	assert.ErrorIs(t, err, botrecord.ErrTooManyBots)
	declarePersonal(t, s, ben, "Ben's")

	require.NoError(t, s.DeletePersonal(ctx, ada, b.GRN, ""))
	_, err = s.GetPersonal(ctx, b.GRN)
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound)

	require.NoError(t, users.Delete(ctx, ada))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ada.String()),
		"a deleted person's bots go with them")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ben.String()))
	_, _, err = botrecord.DeclarePersonal(ctx, s, ada, botrecord.Declaration{Name: "after"})
	assert.ErrorIs(t, err, botrecord.ErrBotNotFound, "a deleted person declares none")
}

// Two PCs of one person, as each drew its ID.
const (
	deskPC = "desk-0123456789abcdef"
	lapPC  = "lap-0123456789abcdef"
)

// TestBotRecord_ABotIsOfThePCThatDeclaredIt holds ADR-0395 decision 18
// at the store: a record that names no PC is taken by the first that
// declares its name, keeping its GRN and its switch, a PC holds one bot
// of a name, and a record of a PC is replaced and deleted by that PC
// alone.
func TestBotRecord_ABotIsOfThePCThatDeclaredIt(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	users := userpg.New(p)
	s := botrecordpg.New(p)
	ada, ben := createPerson(t, users, "ada"), createPerson(t, users, "ben")
	declare := func(owner grn.GRN, d botrecord.Declaration) (botrecord.PersonalBot, bool) {
		b, declared, err := botrecord.DeclarePersonal(ctx, s, owner, d)
		require.NoError(t, err)
		return b, declared
	}

	first, second := declarePersonal(t, s, ada, "Reviewer"), declarePersonal(t, s, ada, "Reviewer")
	_, err := s.SwitchPersonal(ctx, ada, first.GRN, true)
	require.NoError(t, err)

	bens, declared := declare(ben, botrecord.Declaration{Name: "Reviewer", PC: deskPC, PCName: "Ben's"})
	assert.True(t, declared, "another person's record is not taken")
	assert.Equal(t, ben, bens.Owner)

	taken, declared := declare(ada, botrecord.Declaration{Name: "Reviewer", PC: deskPC, PCName: "Desk"})
	assert.False(t, declared)
	assert.Equal(t, first.GRN, taken.GRN, "the oldest that names no PC is taken")
	assert.NotNil(t, taken.SwitchedOffAt, "a bot that was off stays off")
	assert.Equal(t, [2]string{deskPC, "Desk"}, [2]string{taken.PC, taken.PCName})

	again, declared := declare(ada, botrecord.Declaration{Name: "Reviewer", PC: deskPC})
	assert.False(t, declared)
	assert.Equal(t, first.GRN, again.GRN, "its own is answered before one that names no PC")
	got, err := s.GetPersonal(ctx, first.GRN)
	require.NoError(t, err)
	assert.Equal(t, [2]string{deskPC, ""}, [2]string{got.PC, got.PCName}, "the name is the last declaration's")
	got, err = s.GetPersonal(ctx, second.GRN)
	require.NoError(t, err)
	assert.Empty(t, got.PC, "the other record is left as it is")

	_, err = p.Exec(ctx, "UPDATE personal_bots SET created_at = created_at - interval '1 day' WHERE grn = $1", second.GRN.String())
	require.NoError(t, err)
	again, declared = declare(ada, botrecord.Declaration{Name: "Reviewer", PC: deskPC})
	assert.False(t, declared)
	assert.Equal(t, first.GRN, again.GRN, "nor is an older one that names no PC answered before its own")

	lap, declared := declare(ada, botrecord.Declaration{Name: "Reviewer", PC: lapPC})
	assert.False(t, declared)
	assert.Equal(t, second.GRN, lap.GRN)
	third, declared := declare(ada, botrecord.Declaration{Name: "Reviewer", PC: "tab-0123456789abcdef"})
	assert.True(t, declared, "with none left to take, a new one is recorded")
	assert.NotContains(t, []grn.GRN{first.GRN, second.GRN}, third.GRN)

	_, _, err = botrecord.DeclarePersonal(ctx, s, ada, botrecord.Declaration{Name: "Reviewer"})
	assert.ErrorIs(t, err, botrecord.ErrOtherPC)
	plain, declared := declare(ada, botrecord.Declaration{Name: "Writer", PCName: "Desk"})
	assert.True(t, declared, "a name no PC holds is declared with no PC")
	assert.Empty(t, plain.PCName, "a name is kept beside a PC alone")

	assert.ErrorIs(t, s.DeletePersonal(ctx, ada, first.GRN, ""), botrecord.ErrOtherPC)
	assert.ErrorIs(t, s.DeletePersonal(ctx, ada, first.GRN, lapPC), botrecord.ErrOtherPC)
	assert.ErrorIs(t, s.DeletePersonal(ctx, ben, first.GRN, deskPC), botrecord.ErrBotNotFound)
	_, err = s.GetPersonal(ctx, first.GRN)
	require.NoError(t, err, "a refused deletion deletes nothing")
	require.NoError(t, s.DeletePersonal(ctx, ada, first.GRN, deskPC))
	require.NoError(t, s.DeletePersonal(ctx, ada, plain.GRN, deskPC), "a record that names no PC is anybody's of the owner's")
}

// TestBotRecord_ADeclarationSetsOrRemovesTheNameAndTheLook holds garam
// ADR-0401 decision 4 and ADR-0403: with and without a PC, a
// declaration keeps the display name and the look it carries and no
// other.
func TestBotRecord_ADeclarationSetsOrRemovesTheNameAndTheLook(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botrecordpg.New(p)
	ada := createPerson(t, userpg.New(p), "ada")
	declare := func(d botrecord.Declaration) botrecord.PersonalBot {
		b, _, err := botrecord.DeclarePersonal(ctx, s, ada, d)
		require.NoError(t, err)
		got, err := s.GetPersonal(ctx, b.GRN)
		require.NoError(t, err)
		assert.Equal(t, d.DisplayName, b.DisplayName, "answered")
		assert.Equal(t, d.DisplayName, got.DisplayName, "and kept")
		assert.Equal(t, d.Look, b.Look, "answered")
		assert.Equal(t, d.Look, got.Look, "and kept")
		assert.Equal(t, d.AI, b.AI, "answered")
		assert.Equal(t, d.AI, got.AI, "and kept")
		return got
	}

	plain := declare(botrecord.Declaration{Name: "bot-2", DisplayName: "검토 봇", Look: botlook.Look{Color: "mint", Head: "beret"},
		AI: botrecord.AI{Engine: "claude-code", Model: "claude-opus-5-6"}})
	bound := declare(botrecord.Declaration{Name: "bot-2", PC: deskPC, DisplayName: "첫 이름", Look: botlook.Look{Color: "coral", Face: "glasses", Tool: "pen"},
		AI: botrecord.AI{Engine: "codex"}})
	assert.Equal(t, plain.GRN, bound.GRN, "the record a PC takes")
	renamed := declare(botrecord.Declaration{Name: "bot-2", PC: deskPC, DisplayName: "새 이름", Look: botlook.Look{Color: "coral"}})
	assert.Equal(t, plain.GRN, renamed.GRN, "a rename is the same bot")
	declare(botrecord.Declaration{Name: "bot-2", PC: deskPC})
}

// TestBotRecord_ConcurrentDeclarationsOfOnePCAreOneBot holds that a
// PC's bot is recorded once however many declarations of it come at
// once, and that two PCs do not both take one record.
func TestBotRecord_ConcurrentDeclarationsOfOnePCAreOneBot(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botrecordpg.New(p)
	ada := createPerson(t, userpg.New(p), "ada")
	declarePersonal(t, s, ada, "bot")

	type answer struct {
		pc   string
		bot  grn.GRN
		made bool
		err  error
	}
	const each = 12
	answers := make(chan answer, 2*each)
	var wg sync.WaitGroup
	for i := range 2 * each {
		pc := []string{deskPC, lapPC}[i%2]
		wg.Go(func() {
			b, made, err := botrecord.DeclarePersonal(ctx, s, ada, botrecord.Declaration{Name: "bot", PC: pc})
			answers <- answer{pc, b.GRN, made, err}
		})
	}
	wg.Wait()
	close(answers)

	bots, made := map[string]grn.GRN{}, 0
	for a := range answers {
		require.NoError(t, a.err)
		if a.made {
			made++
		}
		if held, ok := bots[a.pc]; ok {
			assert.Equal(t, held, a.bot, "one PC is answered one bot")
		}
		bots[a.pc] = a.bot
	}
	assert.NotEqual(t, bots[deskPC], bots[lapPC])
	assert.Equal(t, 1, made, "one took the record there was, and one new record was made")
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ada.String()))
}

// TestBotRecord_AnOrganizationsBotSwitchIsKeptUntilUndone holds the
// one-bot switch of ADR-0362 decision 9 at the store: a repeat keeps
// when it was first switched off, switching on clears it, and the
// organization's deletion takes its switches with it.
func TestBotRecord_AnOrganizationsBotSwitchIsKeptUntilUndone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	createOrgs(t, p, "acme")
	s := botrecordpg.New(p)
	reviewer := scopedGRN("acme", botrecord.ServiceType, "reviewer")
	acme := orgRootGRN("acme")

	sw, err := s.SwitchOf(ctx, acme, reviewer)
	require.NoError(t, err)
	assert.Nil(t, sw.SwitchedOffAt)
	first, err := s.SetSwitch(ctx, acme, reviewer, true)
	require.NoError(t, err)
	require.NotNil(t, first.SwitchedOffAt)
	again, err := s.SetSwitch(ctx, acme, reviewer, true)
	require.NoError(t, err)
	assert.Equal(t, first.SwitchedOffAt.UTC(), again.SwitchedOffAt.UTC())
	off, err := s.SwitchedOff(ctx, acme, reviewer)
	require.NoError(t, err)
	assert.True(t, off)

	on, err := s.SetSwitch(ctx, acme, reviewer, false)
	require.NoError(t, err)
	assert.Nil(t, on.SwitchedOffAt)
	off, err = s.SwitchedOff(ctx, acme, reviewer)
	require.NoError(t, err)
	assert.False(t, off)

	_, err = s.SetSwitch(ctx, acme, reviewer, true)
	require.NoError(t, err)
	require.NoError(t, deleteOrg(ctx, orgpg.New(p).WithKeys(keySpace(t, p)), orgRootGRN("acme")))
	assert.Equal(t, 0, countRows(t, p, "SELECT count(*) FROM bot_switch_offs"), "a deleted organization's switches go with it")
}

// TestBotRecord_TheIssuerRefusesWhatTheRecordsRefuse holds the
// exchange's refusals of the S4 row on garam's own stores: a declared
// bot is its organization's and a personal one its person's, a bot
// switched off of either kind is refused, and a deleted person's bot
// is no bot's.
func TestBotRecord_TheIssuerRefusesWhatTheRecordsRefuse(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	device := declarationRecords(t, p, 1)[0]
	users := userpg.New(p)
	s := botrecordpg.New(p)
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	issuer, err := identity.NewIssuer(issuerURL, key, authnpg.NewSessionStore(p), nil,
		identity.WithBotOwners(registrationpg.NewOwners(p), orgpg.New(p).WithKeys(keySpace(t, p)), s), identity.WithPlacedBots(botpg.New(p, keySpace(t, p))), identity.WithRuns(botrunpg.New(p)))
	require.NoError(t, err)

	declared := declareClusterBot(t, registrationWorld{org: orgRootGRN("acme"), pool: p}, device, "reviewer")
	ada := createPerson(t, users, "ada")
	personal := declarePersonal(t, s, ada, "Reviewer").GRN

	owner, err := issuer.DeclaredOwner(ctx, device, declared)
	require.NoError(t, err)
	assert.Equal(t, orgRootGRN("acme"), owner, "a declared bot's owner is its organization")
	owner, err = issuer.RegisteredOwner(ctx, personal)
	require.NoError(t, err)
	assert.Equal(t, ada, owner, "a personal bot's owner is its person")

	_, err = s.SetSwitch(ctx, orgRootGRN("acme"), declared, true)
	require.NoError(t, err)
	_, err = issuer.DeclaredOwner(ctx, device, declared)
	assert.ErrorIs(t, err, identity.ErrBotSwitchedOff)
	_, err = s.SwitchPersonal(ctx, ada, personal, true)
	require.NoError(t, err)
	_, err = issuer.RegisteredOwner(ctx, personal)
	assert.ErrorIs(t, err, identity.ErrBotSwitchedOff)

	_, err = s.SwitchPersonal(ctx, ada, personal, false)
	require.NoError(t, err)
	_, err = issuer.RegisteredOwner(ctx, personal)
	require.NoError(t, err, "switched back on, it is answered again")
	require.NoError(t, users.Delete(ctx, ada))
	_, err = issuer.RegisteredOwner(ctx, personal)
	assert.ErrorIs(t, err, identity.ErrNotDelegable, "a deleted person's bot is no bot's")
}

// TestBotRecord_ASwitchGoesWithItsBot holds that a bot's switch does
// not outlive the bot: a registration that ends or is deleted, and a
// declaration that is tombstoned or deleted, take the switch with
// them, so a bot declared again under a freed identifier starts on.
func TestBotRecord_ASwitchGoesWithItsBot(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	createOrgs(t, p, "acme")
	s := botrecordpg.New(p)
	acme := orgRootGRN("acme")
	ada := createPerson(t, userpg.New(p), "ada")
	switches := func() int { return countRows(t, p, "SELECT count(*) FROM bot_switch_offs") }
	off := func(bot grn.GRN) {
		t.Helper()
		_, err := s.SetSwitch(ctx, acme, bot, true)
		require.NoError(t, err)
	}

	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`,
		acme.String(), ada.String())
	registered := scopedGRN("acme", botrecord.ServiceType, "registered")
	execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`, registered.String(), acme.String(), ada.String())
	off(registered)
	require.Equal(t, 1, switches())
	execSQL(t, p, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, registered.String())
	assert.Equal(t, 0, switches(), "an ended registration takes its switch")
	off(registered)
	execSQL(t, p, `DELETE FROM registered_bots WHERE grn = $1`, registered.String())
	assert.Equal(t, 0, switches(), "a deleted registration takes its switch")

	execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, kind)
		VALUES ('grn:acme/iam/instance/i1', $1, 'grn:acme/iam/installation/codehub', $2, now(), 'i1', '')`,
		acme.String(), ada.String())
	declare := func(id string) {
		execSQL(t, p, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		execSQL(t, p, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, 'grn:acme/iam/instance/i1', 1, 'Bot', 'default', $1, '{}'::jsonb, 1, false, now(), now())`, id)
	}
	declare("tombstoned")
	declare("deleted")
	off(scopedGRN("acme", botrecord.ServiceType, "tombstoned"))
	off(scopedGRN("acme", botrecord.ServiceType, "deleted"))
	require.Equal(t, 2, switches())
	execSQL(t, p, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = 'tombstoned'`)
	assert.Equal(t, 1, switches(), "a tombstoned declaration takes its switch")
	execSQL(t, p, `DELETE FROM bot_declarations WHERE id = 'deleted'`)
	assert.Equal(t, 0, switches(), "a deleted declaration takes its switch")
}

// TestBotRecord_ConcurrentDeclarationsStopAtTheCap holds that the cap
// is kept under concurrency: more declarations than a person may hold,
// made at once, leave exactly botrecord.MaxPersonalBots.
func TestBotRecord_ConcurrentDeclarationsStopAtTheCap(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botrecordpg.New(p)
	ada := createPerson(t, userpg.New(p), "ada")

	const attempts = botrecord.MaxPersonalBots + 20
	errs := make(chan error, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := botrecord.DeclarePersonal(ctx, s, ada, botrecord.Declaration{Name: "bot"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	declared, refused := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			declared++
		case errors.Is(err, botrecord.ErrTooManyBots):
			refused++
		default:
			require.NoError(t, err)
		}
	}
	assert.Equal(t, botrecord.MaxPersonalBots, declared)
	assert.Equal(t, attempts-botrecord.MaxPersonalBots, refused)
	assert.Equal(t, botrecord.MaxPersonalBots,
		countRows(t, p, "SELECT count(*) FROM personal_bots WHERE owner_grn = $1", ada.String()))
}
