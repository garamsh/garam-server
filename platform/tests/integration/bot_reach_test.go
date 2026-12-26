package integration_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func orgOfInstance(t *testing.T, p *pgxpool.Pool, instance grn.GRN) grn.GRN {
	t.Helper()
	var of string
	require.NoError(t, p.QueryRow(context.Background(), "SELECT org_grn FROM instances WHERE grn = $1", instance.String()).Scan(&of))
	g, err := grn.Parse(of)
	require.NoError(t, err)
	return g
}

// handedTo is the internet and hosts of each Bot in a full set of g.
func handedTo(t *testing.T, s *botpg.Store, g grn.GRN) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, c := range page(t, s, g, "", 100).Changes {
		var o struct {
			Spec struct {
				Permissions struct {
					Internet string `json:"internet"`
					Egress   []struct {
						Host string `json:"host"`
					} `json:"egress"`
				} `json:"permissions"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(c.Object, &o))
		said := o.Spec.Permissions.Internet
		for _, e := range o.Spec.Permissions.Egress {
			said += " " + e.Host
		}
		out[c.ID] = said
	}
	return out
}

func reachPatch(internet string, hosts ...string) org.Patch {
	by, _ := grn.Parse("grn:acme/iam/user/owner")
	return org.Patch{BotInternet: &internet, BotHosts: &hosts, By: by}
}

// TestBotReach_AChangeReachesTheDeclarationsItChanges holds ADR-0431
// decision 4 against the store: the setting is laid over what a
// connector is given and not over what is stored, a change raises the
// generation of each declaration it changes and records who made it,
// one that changes nothing raises none, and another organization's
// bots stand as they were.
func TestBotReach_AChangeReachesTheDeclarationsItChanges(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s, orgs := botpg.New(p), orgpg.New(p)
	g := declarationRecords(t, p, 1)[0]
	of := orgOfInstance(t, p, g)
	other := instancesOf(t, p, connectorInstallation(t, p, "globex"), 1)[0]
	_, _, err := s.Declare(ctx, g, "one", object(t, "bot-one"))
	require.NoError(t, err)
	_, _, err = s.Declare(ctx, other, "theirs", object(t, "bot-theirs"))
	require.NoError(t, err)
	before := page(t, s, g, "", 100).Cursor

	got, err := orgs.UpdateOrg(ctx, of, reachPatch(org.BotInternetListed, "a.example.com"))
	require.NoError(t, err)
	assert.Equal(t, org.BotInternetListed, got.BotInternet)
	assert.Equal(t, []string{"a.example.com"}, got.BotHosts)
	assert.Equal(t, []string{"apply one 2"}, idsOf(page(t, s, g, before, 100)))
	assert.Equal(t, map[string]string{"one": "Listed a.example.com"}, handedTo(t, s, g))
	held, err := s.GetDeclaration(ctx, g, "one")
	require.NoError(t, err)
	assert.NotContains(t, string(held.Object.JSON()), "a.example.com", "the stored declaration keeps what the bot's settings name")
	assert.Equal(t, map[string]string{"theirs": ""}, handedTo(t, s, other))
	theirs, err := s.GetDeclaration(ctx, other, "theirs")
	require.NoError(t, err)
	assert.Equal(t, int64(1), theirs.Generation)

	at := page(t, s, g, "", 100).Cursor
	_, err = orgs.UpdateOrg(ctx, of, reachPatch(org.BotInternetListed, "a.example.com"))
	require.NoError(t, err)
	assert.Empty(t, page(t, s, g, at, 100).Changes, "the same setting again raises nothing")

	_, err = orgs.UpdateOrg(ctx, of, reachPatch(org.BotInternetOpen))
	require.NoError(t, err)
	assert.Equal(t, []string{"apply one 3"}, idsOf(page(t, s, g, at, 100)))
	assert.Equal(t, map[string]string{"one": ""}, handedTo(t, s, g))

	at = page(t, s, g, "", 100).Cursor
	_, err = orgs.UpdateOrg(ctx, of, reachPatch(org.BotInternetOpen, "b.example.com"))
	require.NoError(t, err)
	assert.Empty(t, page(t, s, g, at, 100).Changes, "hosts listed while the internet is open change nothing handed out")

	var changes int
	require.NoError(t, p.QueryRow(ctx,
		"SELECT count(*) FROM audit_bot_reach_changes WHERE org_grn = $1 AND actor_grn = $2",
		of.String(), reachPatch("").By.String()).Scan(&changes))
	assert.Equal(t, 3, changes, "each change is recorded with who made it, and no change is not one")
}

// TestBotReach_ADeclarationWrittenWhileItChangesIsReached has a new
// declaration and the change race: whichever commits first, the log
// after it ends on the declaration at a position the change knows, so
// a connector that reads on is not left the older answer.
func TestBotReach_ADeclarationWrittenWhileItChangesIsReached(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s, orgs := botpg.New(p), orgpg.New(p)
	g := declarationRecords(t, p, 1)[0]
	of := orgOfInstance(t, p, g)

	// Holding the instance's row has both wait at it, so they run
	// against each other rather than one after the other by chance.
	holding, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = holding.Rollback(ctx) }()
	_, err = holding.Exec(ctx, "SELECT 1 FROM instances WHERE grn = $1 FOR NO KEY UPDATE", g.String())
	require.NoError(t, err)

	declared, changed := make(chan error, 1), make(chan error, 1)
	var started sync.WaitGroup
	started.Add(1)
	go func() {
		started.Done()
		_, _, err := s.Declare(ctx, g, "one", object(t, "bot-one"))
		declared <- err
	}()
	started.Wait()
	waitingOnLock(t, p, 1)
	go func() {
		_, err := orgs.UpdateOrg(ctx, of, reachPatch(org.BotInternetListed, "a.example.com"))
		changed <- err
	}()
	waitingOnLock(t, p, 2)
	require.NoError(t, holding.Commit(ctx))
	require.NoError(t, <-declared)
	require.NoError(t, <-changed)

	log := page(t, s, g, "c.0", 100)
	assert.Equal(t, []string{"apply one 1", "apply one 2"}, idsOf(log),
		"the change raised the declaration written ahead of it")
	assert.Equal(t, map[string]string{"one": "Listed a.example.com"}, handedTo(t, s, g))
}

// waitingOnLock waits until n sessions of the test database wait on a
// lock.
func waitingOnLock(t *testing.T, p *pgxpool.Pool, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return countRows(t, p, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) >= n
	}, 10*time.Second, 10*time.Millisecond)
}
