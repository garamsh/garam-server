package cli

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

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
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// CompanyParts are what a company's file is made of: one of each package
// that has something of an organization's to take along (ADR-0479
// decision 4). rules answers what the policy service has, and mail is
// the store email's attachments are read from.
func CompanyParts(pool *pgxpool.Pool, documents *documentpg.Store, mail blob.Store, rules policyrelay.Exporter) []orgexport.Part {
	return []orgexport.Part{
		orgpg.New(pool),
		orgservicepg.New(pool),
		botpg.New(pool, documents),
		botrecordpg.New(pool),
		botpluginpg.New(pool),
		registrationpg.New(pool, documents),
		seatpg.New(pool, documents),
		contactpg.New(pool, documents),
		orgexportpg.NewConnections(pool),
		documents,
		taskpg.New(documents.Scoped(seal.Tasks)),
		// Before the changes, which a rule's record names one of.
		policyrelay.NewExport(rules, userpg.New(pool)),
		auditpg.NewEventStore(pool),
		agentemailpg.NewExport(pool, documents, mail),
		staffaccesspg.New(documents.Scoped(seal.StaffGrants)),
	}
}

// orgExports is what owners prepare and download companies' data by
// (ADR-0479), nil without a store of files. Its files are made until ctx
// is done or stop is called, which waits until what was being made is
// given back to the other processes.
func orgExports(ctx context.Context, registry prometheus.Registerer, pool *pgxpool.Pool, documents *documentpg.Store, rules policyrelay.Exporter, files coworkFiles) (exports orgexport.Service, stop func(), err error) {
	if files.Store == nil {
		return nil, func() {}, nil
	}
	rows := orgexportpg.New(pool, documents.Scoped(seal.Exports))
	if err := rows.RegisterMetrics(registry); err != nil {
		return nil, nil, err
	}
	exports = orgexport.NewService(rows, files.Store, CompanyParts(pool, documents, files.Store, rules), orgexport.Room{
		// As much as an organization may keep of files and of pages.
		File: files.FilesLimit + document.SpaceLimitBytes, Together: files.ExportsLimit, Kept: keptBy(documents),
	}, orgexport.DefaultPace)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		exports.Run(ctx)
	}()
	return exports, func() {
		cancel()
		<-done
	}, nil
}

// keptBy answers what an organization keeps of pages and of files.
func keptBy(documents *documentpg.Store) func(ctx context.Context, org grn.GRN) (int64, error) {
	return func(ctx context.Context, org grn.GRN) (int64, error) {
		pages, err := documents.Usage(ctx, org)
		if err != nil {
			return 0, err
		}
		files, err := documents.FilesUsage(ctx, org)
		return pages + files.Used, err
	}
}
