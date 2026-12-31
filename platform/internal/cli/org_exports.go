package cli

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	orgexportpg "github.com/garamsh/garam-server/platform/internal/orgexport/postgres"
)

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
