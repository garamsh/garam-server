package integration_test

import (
	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// accountsOn is the store of accounts as the program composes it.
func accountsOn(p *pgxpool.Pool) *accountpg.Store {
	return accountpg.New(p).WithCowork(documentpg.EraseEventsOf)
}
