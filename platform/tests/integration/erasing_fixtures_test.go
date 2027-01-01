package integration_test

import (
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// erasuresOn asks the services the program knows.
func erasuresOn(p *pgxpool.Pool) *orgservicepg.Erasures {
	return orgservicepg.NewErasures(p, map[string]orgservice.Erasure{orgservice.Cowork: documentpg.New(p, nil, nil)},
		func(string, grn.GRN, error) {})
}

// poolOf is the pool of each store orgsOn made, for a test that asks the
// services as the deletion's route does.
var poolOf sync.Map

// orgsOn is the store of organizations as the program composes it.
func orgsOn(p *pgxpool.Pool) *orgpg.Store {
	s := orgpg.New(p).WithServices(erasuresOn(p))
	poolOf.Store(s, p)
	return s
}

// accountsOn is the store of accounts as the program composes it.
func accountsOn(p *pgxpool.Pool) *accountpg.Store {
	return accountpg.New(p).WithServices(erasuresOn(p))
}
