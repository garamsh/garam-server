package integration_test

import (
	"bytes"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// erasuresOn asks the services the program knows.
func erasuresOn(p *pgxpool.Pool) *orgservicepg.Erasures {
	return orgservicepg.NewErasures(p, map[string]orgservice.Erasure{orgservice.Cowork: documentpg.New(p, nil, nil)},
		func(string, grn.GRN, error) {})
}

// keysOn is keySpace for a store that is made with no test at hand.
func keysOn(p *pgxpool.Pool) *sealpg.KeySpace {
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	if err != nil {
		panic(err)
	}
	return sealpg.NewKeySpace(p, seal.NewKeyring(seal.NewFileRoot(sealer)).SealingWords(true))
}

// poolOf is the pool of each store orgsOn made, for a test that asks the
// services as the deletion's route does.
var poolOf sync.Map

// orgsOn is the store of organizations as the program composes it.
func orgsOn(p *pgxpool.Pool) *orgpg.Store { return orgsWith(p, keysOn(p)) }

// orgsWith is orgsOn with keys of the test's own.
func orgsWith(p *pgxpool.Pool, keys sealedtext.KeySpace) *orgpg.Store {
	s := orgpg.New(p).WithKeys(keys).WithServices(erasuresOn(p))
	poolOf.Store(s, p)
	return s
}

// accountsOn is the store of accounts as the program composes it.
func accountsOn(p *pgxpool.Pool) *accountpg.Store {
	return accountpg.New(p, keysOn(p)).WithServices(erasuresOn(p))
}
