package integration_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// accountsOn is the store of accounts as the program composes it.
func accountsOn(t *testing.T, p *pgxpool.Pool) *accountpg.Store {
	t.Helper()
	return accountpg.New(p, keySpace(t, p)).WithCowork(documentpg.EraseEventsOf)
}
