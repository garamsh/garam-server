package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// accountsErasedEvery is how often `serve api` looks for accounts past the
// date they are erased on (garam ADR-0420).
const accountsErasedEvery = time.Minute

// eraseAccounts starts erasing the accounts that are due, until ctx is
// done.
func eraseAccounts(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, registry prometheus.Registerer) error {
	stuck := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "garam_account_deletions_stuck",
		Help: "Accounts an hour or more past the date they are erased on, or -1 where they could not be counted.",
	})
	if err := registry.Register(stuck); err != nil {
		return errorx.Wrap(err, "register the stuck deletions gauge", errorx.KindInternal)
	}
	go account.NewErasing(accountpg.New(pool),
		func(n int) { stuck.Set(float64(n)) },
		func(who grn.GRN, err error) {
			attrs := []any{slog.String("user_id", who.String()), slog.String("error", err.Error())}
			if held, ok := errors.AsType[*account.LastOwnerError](err); ok {
				attrs = append(attrs, slog.Any("organizations", held.GRNs()))
			}
			logger.ErrorContext(ctx, "account not erased", attrs...)
		}, time.Now).Run(ctx, accountsErasedEvery)
	return nil
}

// newAccountDeletionCommand constructs `garam account-deletion
// save|restore`: what a backup restored in a database's place is told of
// the deletions asked for, taken back and carried out since
// (docs/architecture/deployment-needs.md §Restoring a backup).
func newAccountDeletionCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "account-deletion", Short: "Carry the deletions of accounts over to a restored database"}
	var lost bool
	var erased, owners []string
	restore := &cobra.Command{
		Use:   "restore",
		Short: "Make the deletions of a restored database those of the one it replaces",
		Long: "Make the deletions of a restored database those of the one it replaces, " +
			"as `save` wrote them, read from standard input, and erase every account that is due. " +
			"Run it after the migrations and before any api. It ends with an error while an " +
			"account that is due is left, and may be run again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(erased) > 0 && !lost {
				return errorx.New(errorx.KindInvalidArgument, "--erased is for --lost: what was saved names who was erased")
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			accounts := accountpg.New(pool)
			var ledger account.Ledger
			if lost {
				ledger, err = accounts.Ledger(cmd.Context())
				ledger = ledger.Lost(time.Now(), erased)
			} else {
				ledger, err = account.ReadLedger(cmd.InOrStdin())
			}
			if err != nil {
				return err
			}
			for _, o := range owners {
				organization, person, ok := strings.Cut(o, "=")
				if !ok {
					return errorx.New(errorx.KindInvalidArgument, "--owner is <organization GRN>=<user GRN>")
				}
				ledger.Owners[organization] = append(ledger.Owners[organization], person)
			}
			return restoreDeletions(cmd, accounts, ledger)
		},
	}
	restore.Flags().BoolVar(&lost, "lost", false, "nothing was saved: give every account that waits the whole wait from now")
	restore.Flags().StringArrayVar(&erased, "erased", nil, "with --lost, the GRN of an account known to have been erased (repeatable)")
	restore.Flags().StringArrayVar(&owners, "owner", nil, "who is to own an organization a deleted account alone owns, <organization GRN>=<user GRN> (repeatable)")
	cmd.AddCommand(&cobra.Command{
		Use:   "save",
		Short: "Print what a database says of the deletions of its accounts, before a backup replaces it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			ledger, err := accountpg.New(pool).Ledger(cmd.Context())
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(ledger)
		},
	}, restore)
	return cmd
}

// restoreDeletions restores ledger, prints what became of it and answers
// an error where an account that is due is left.
func restoreDeletions(cmd *cobra.Command, accounts account.Restorer, ledger account.Ledger) error {
	erased, left, err := account.Restore(cmd.Context(), accounts, ledger)
	if err != nil {
		return err
	}
	now, err := accounts.Ledger(cmd.Context())
	if err != nil {
		return err
	}
	cmd.Printf("%d erased, %d waiting for their date, %d left\n", erased, len(now.Waiting)-len(left), len(left))
	for _, l := range left {
		why := l.Err.Error()
		if held, ok := errors.AsType[*account.LastOwnerError](l.Err); ok {
			why = "alone owns " + strings.Join(held.GRNs(), ", ")
		}
		cmd.Printf("left: %s: %s\n", l.Account, why)
	}
	if len(left) > 0 {
		return errorx.New(errorx.KindFailedPrecondition, fmt.Sprintf("%d accounts are still to be erased", len(left)))
	}
	return nil
}
