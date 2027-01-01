package cli

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botpluginpg "github.com/garamsh/garam-server/platform/internal/botplugin/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	orgexportpg "github.com/garamsh/garam-server/platform/internal/orgexport/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
)

// CompanyParts are what a company's file is made of: one of each package
// that has something of an organization's to take along (ADR-0479
// decision 4). The policy service's rules are not among them. mail is the
// store email's attachments are read from.
func CompanyParts(pool *pgxpool.Pool, documents *documentpg.Store, mail blob.Store) []orgexport.Part {
	return []orgexport.Part{
		orgpg.New(pool),
		botpg.New(pool),
		botrecordpg.New(pool),
		botpluginpg.New(pool),
		registrationpg.New(pool, documents),
		seatpg.New(pool, documents),
		contactpg.New(pool),
		orgexportpg.NewConnections(pool),
		documents,
		taskpg.New(documents.Scoped(seal.Tasks)),
		auditpg.NewEventStore(pool),
		agentemailpg.NewExport(pool, documents, mail),
	}
}

// makeOrgExports makes the files of companies' data that parts write
// (ADR-0479) until ctx is done or stop is called, which waits until what
// was being made is given back to the other processes. Without a store
// none is made.
func makeOrgExports(ctx context.Context, pool *pgxpool.Pool, keys orgexportpg.Keys, files coworkFiles, parts ...orgexport.Part) (stop func()) {
	if files.Store == nil {
		return func() {}
	}
	// As much as an organization may keep of files and of pages.
	limit := files.FilesLimit + document.SpaceLimitBytes
	exports := orgexport.NewService(orgexportpg.New(pool, keys), files.Store, parts, limit, orgexport.DefaultPace)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		exports.Run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}
