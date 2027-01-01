package integration_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
)

// TestBotIdentifier_NamesOneBotOfItsOrganization holds that an
// identifier garam drew for a registration is no declaration's, while
// the registration stands and after it is gone, and that the answer is
// the one an identifier no bot ever had gets.
func TestBotIdentifier_NamesOneBotOfItsOrganization(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "identone")
	s := botpg.New(w.pool, keySpace(t, w.pool))
	instance := instancesOf(t, w.pool, connectorIn(t, w.pool, w.org.Identifier), 1)[0]
	registered, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, registered.GRN, registered.SoulVersion)
	require.NoError(t, err)

	for _, id := range []string{registered.GRN.Identifier, registration.IdentifierPrefix + "0123456789abcdef", "reg-any"} {
		_, _, err = s.Declare(ctx, instance, id, object(t, "reviewer"))
		assert.ErrorIs(t, err, bot.ErrDeclarationIDReserved, id)
		_, err = s.BotPlace(ctx, bot.BotGRN(w.org.Identifier, id))
		assert.ErrorIs(t, err, bot.ErrBotNotFound, id)
	}
	kept, err := w.store.Get(ctx, registered.GRN)
	require.NoError(t, err)
	assert.Equal(t, registration.StateActive, kept.State)

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	kept, err = w.store.Get(ctx, registered.GRN)
	require.NoError(t, err)
	assert.Equal(t, registration.StateEnded, kept.State)
	_, _, err = s.Declare(ctx, instance, registered.GRN.Identifier, object(t, "reviewer"))
	assert.ErrorIs(t, err, bot.ErrDeclarationIDReserved)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_identifiers WHERE grn = $1 AND kind = 'registered'`,
		registered.GRN.String()), "nothing gives an identifier back")
}

// TestBotIdentifier_IsHeldByTheSchema holds the rule where a row is
// written past the store: each table takes the identifier, whichever
// has or had it.
func TestBotIdentifier_IsHeldByTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "identschema")
	instance := instancesOf(t, w.pool, connectorIn(t, w.pool, w.org.Identifier), 1)[0]
	declare := `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES (grn_id($1), '` + instance.String() + `', 1, 'Bot', 'team', grn_id($1), '{}'::jsonb, 1, false, now(), now())`
	record := `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, '` + w.org.String() + `', 'pending', 'unknown', now(), now())`
	register := `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, '` + w.org.String() + `', '` + w.owner.String() + `', 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`
	for name, tc := range map[string]struct{ first, remove, second string }{
		"a registration then a declaration":       {register, "", declare},
		"a deleted registration then a record":    {register, `DELETE FROM registered_bots WHERE grn = $1`, record},
		"a deleted record then a declaration":     {record, `DELETE FROM bots WHERE grn = $1`, declare},
		"a deleted declaration then a record":     {declare, `DELETE FROM bot_declarations WHERE id = grn_id($1)`, record},
		"a deleted declaration then registration": {declare, `DELETE FROM bot_declarations WHERE id = grn_id($1)`, register},
	} {
		g := bot.BotGRN(w.org.Identifier, strings.ReplaceAll(name, " ", "-")).String()
		execSQL(t, w.pool, `INSERT INTO bot_declaration_ids (id) VALUES (grn_id($1))`, g)
		execSQL(t, w.pool, tc.first, g)
		if tc.remove != "" {
			execSQL(t, w.pool, tc.remove, g)
		}
		_, err := w.pool.Exec(ctx, tc.second, g)
		assert.ErrorContains(t, err, "bot_identifiers_pkey", name)
	}
	_, err := w.pool.Exec(ctx, record, bot.BotGRN(w.org.Identifier, "reg-record").String())
	assert.ErrorContains(t, err, "garam's to draw")
}

// TestBotIdentifier_IsTakenOnceByTwoWritesAtOnce holds two writes of
// one identifier to one bot: the other is refused, whoever is first.
func TestBotIdentifier_IsTakenOnceByTwoWritesAtOnce(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "identtwice")
	s := botpg.New(w.pool, keySpace(t, w.pool))
	instances := instancesOf(t, w.pool, connectorIn(t, w.pool, w.org.Identifier), 2)
	for round := range 20 {
		id := "shared-" + string(rune('a'+round))
		errs := make([]error, 3)
		var ready, done sync.WaitGroup
		ready.Add(len(errs))
		for n := range errs {
			done.Go(func() {
				ready.Done()
				ready.Wait()
				if n < len(instances) {
					_, _, errs[n] = s.Declare(ctx, instances[n], id, object(t, id))
					return
				}
				_, errs[n] = w.pool.Exec(ctx, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
					VALUES ($1, $2, 'pending', 'unknown', now(), now())`, bot.BotGRN(w.org.Identifier, id).String(), w.org.String())
			})
		}
		done.Wait()
		won := 0
		for n, err := range errs {
			switch {
			case err == nil:
				won++
			case n < len(instances):
				assert.ErrorIs(t, err, bot.ErrDeclarationTaken)
			default:
				assert.ErrorContains(t, err, "bot_identifiers_pkey")
			}
		}
		assert.Equal(t, 1, won, "%s: %v", id, errs)
	}
}

// TestBotIdentifier_LeavesADeclaredBotsLifeAsItWas is the control: a
// bot is declared again under its own identifier, deleted, and followed
// by one of the same name under another.
func TestBotIdentifier_LeavesADeclaredBotsLifeAsItWas(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "identlife")
	s := botpg.New(w.pool, keySpace(t, w.pool))
	instance := instancesOf(t, w.pool, connectorIn(t, w.pool, w.org.Identifier), 1)[0]
	_, created, err := s.Declare(ctx, instance, "decl-first", object(t, "reviewer"))
	require.NoError(t, err)
	assert.True(t, created)
	again, created, err := s.Declare(ctx, instance, "decl-first", object(t, "reviewer"))
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, int64(2), again.Generation)
	place, err := s.BotPlace(ctx, bot.BotGRN(w.org.Identifier, "decl-first"))
	require.NoError(t, err)
	assert.Equal(t, instance, place)
	_, err = s.Tombstone(ctx, instance, "decl-first")
	require.NoError(t, err)
	_, err = s.BotPlace(ctx, bot.BotGRN(w.org.Identifier, "decl-first"))
	assert.ErrorIs(t, err, bot.ErrBotNotFound)
	_, _, err = s.Declare(ctx, instance, "decl-first", object(t, "reviewer"))
	assert.ErrorIs(t, err, bot.ErrDeclarationTombstoned)
	_, created, err = s.Declare(ctx, instance, "decl-second", object(t, "reviewer"))
	require.NoError(t, err)
	assert.True(t, created, "the name is free again")
}
