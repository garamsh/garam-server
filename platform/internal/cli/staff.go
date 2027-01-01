package cli

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	accesslogpg "github.com/garamsh/garam-server/platform/internal/accesslog/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// staffReaders reads GARAM_STAFF_READERS: the GRNs, with commas between
// them, of the accounts that are garam's staff (ADR-0479 decision 9).
// Empty is none. A refusal does not say what was set.
func staffReaders() ([]grn.GRN, error) {
	value := envOr(envStaffReaders, "")
	if value == "" {
		return nil, nil
	}
	accounts, ok := accountsOf(value)
	if !ok {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envStaffReaders)+" is the GRNs of accounts")
	}
	return accounts, nil
}

// sealedRows counts the rows that are in plaintext.
type sealedRows interface {
	Unsealed(ctx context.Context) (map[string]int64, error)
	PlainWords(ctx context.Context) (map[string]int64, error)
}

// allSealed refuses to let staff read where anything an organization
// wrote is in plaintext, or is still written so.
func allSealed(ctx context.Context, rows sealedRows, sealsWords bool) error {
	if !sealsWords {
		return errorx.New(errorx.KindFailedPrecondition, string(envStaffReaders)+" needs "+string(envSealWords)+" true")
	}
	left, err := rows.Unsealed(ctx)
	if err != nil {
		return err
	}
	words, err := rows.PlainWords(ctx)
	if err != nil {
		return err
	}
	maps.Copy(left, words)
	maps.DeleteFunc(left, func(_ string, n int64) bool { return n == 0 })
	if len(left) > 0 {
		return errorx.New(errorx.KindFailedPrecondition, string(envStaffReaders)+" is refused while rows are in plaintext in "+
			strings.Join(slices.Sorted(maps.Keys(left)), ", "))
	}
	return nil
}

// serveStaff serves what an owner allows garam's staff to read, and the
// routes they read by, where accounts are staff. What they read is read
// over connections of their own, which close ends.
func serveStaff(ctx context.Context, srv *api.Server, readers []grn.GRN, pool *pgxpool.Pool, documents *documentpg.Store,
	engine document.Engine, keys *seal.Keyring, files coworkFiles) (closes func(), err error) {
	if len(readers) == 0 {
		return func() {}, nil
	}
	if err := allSealed(ctx, documents, keys.SealsWords()); err != nil {
		return nil, err
	}
	reads, err := staffaccesspg.PoolToRead(ctx, pool.Config())
	if err != nil {
		return nil, err
	}
	pages := documentpg.New(reads, engine, keys).WithFiles(documentpg.Files{Store: files.Store})
	srv.WithStaffGrants(staffaccesspg.New(documents.Scoped(seal.StaffGrants))).WithStaffReading(api.StaffReading{
		Readers: readers, Readings: staffaccesspg.NewReadings(pool), Documents: pages, Tasks: taskpg.New(pages.Scoped(seal.Tasks)),
		Bots: []api.BotSettings{botpg.New(reads, pages), registrationpg.New(reads, pages), botrecordpg.New(reads)},
		Runs: botrunpg.New(reads), Records: accesslogpg.New(reads),
	})
	return reads.Close, nil
}

// refusedWithStaff is run, a command that writes content in plaintext,
// refused before anything else while accounts are staff.
func refusedWithStaff(run func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		readers, err := staffReaders()
		if err != nil {
			return err
		}
		if len(readers) > 0 {
			return errorx.New(errorx.KindFailedPrecondition, "nothing is written in plaintext while "+string(envStaffReaders)+" is set")
		}
		return run(cmd, args)
	}
}
