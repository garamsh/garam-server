package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// accountsErasedEvery is how often `serve api` looks for accounts past the
// date they are erased on (garam ADR-0420).
const accountsErasedEvery = time.Minute

// eraseAccounts starts erasing the accounts that are due, until ctx is
// done.
func eraseAccounts(ctx context.Context, pool *pgxpool.Pool, keys sealedtext.KeySpace, photos photo.Service, logger *slog.Logger, registry prometheus.Registerer) error {
	stuck := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "garam_account_deletions_stuck",
		Help: "Accounts an hour or more past the date they are erased on, or -1 where they could not be counted.",
	})
	if err := registry.Register(stuck); err != nil {
		return errorx.Wrap(err, "register the stuck deletions gauge", errorx.KindInternal)
	}
	go account.NewErasing(clearingPhotos{Eraser: accountpg.New(pool, keys).WithCowork(documentpg.EraseEventsOf), photos: photos},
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

// clearingPhotos deletes an erased account's photo at once, not at the
// next sweep.
type clearingPhotos struct {
	account.Eraser
	photos photo.Service
}

// Erase implements account.Eraser.
func (c clearingPhotos) Erase(ctx context.Context, who grn.GRN) error {
	if err := c.Eraser.Erase(ctx, who); err != nil {
		return err
	}
	// The account is erased either way; the sweep tries again.
	if err := c.photos.Clear(ctx); err != nil {
		slog.WarnContext(ctx, "an erased account's photo was not removed", slog.String("error", err.Error()))
	}
	return nil
}

// noRoot stands for a root key the command was not given, and answers why
// to whatever asks for it.
type noRoot struct{ why error }

func (r noRoot) Wrap(context.Context, []byte) (string, error)   { return "", r.why }
func (r noRoot) Unwrap(context.Context, string) ([]byte, error) { return nil, r.why }
func (r noRoot) Rewrap(context.Context, string) (string, error) { return "", r.why }

// newAccountDeletionCommand constructs `garam account-deletion
// save|restore`: what a backup restored in a database's place is told of
// the accounts and organizations deleted since
// (docs/architecture/deployment-needs.md §Restoring a backup).
func newAccountDeletionCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "account-deletion", Short: "Carry the deletions of accounts and organizations over to a restored database"}
	var from restoreFlags
	restore := &cobra.Command{
		Use:   "restore [file]",
		Short: "Make the deletions of a restored database those of the one it replaces",
		Long: "Make the deletions of a restored database those of the one it replaces, " +
			"as `save` wrote them to the file, erase every account that is due, end every sign-in " +
			"and take every app connection. It prints what it would do and does it with --confirm alone. " +
			"Run it after the migrations and before any api. It ends with an error while an " +
			"account that is due is left, and may be run again until it does not. " +
			"Once messages or orders are sealed it takes the root key `serve api` takes too, and GARAM_SEAL_WORDS as it is set there.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if from.lost == (len(args) == 1) {
				return errorx.New(errorx.KindInvalidArgument, "name the file `save` wrote, or --lost where there is none")
			}
			if len(from.erased) > 0 && !from.lost {
				return errorx.New(errorx.KindInvalidArgument, "--erased is for --lost: what was saved names who was erased")
			}
			cmd.SetContext(orgchange.ByGaram(cmd.Context()))
			// An account that is erased leaves messages to others, sealed
			// under their keys. Where no message is sealed, none is asked
			// for, and the command runs without a root key as it did.
			keys, err := coworkKeys()
			if err != nil {
				keys = seal.NewKeyring(noRoot{err})
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			return restoreDeletions(cmd, accountpg.New(pool, sealpg.NewKeySpace(pool, keys)).WithCowork(documentpg.EraseEventsOf), args, from)
		},
	}
	restore.Flags().BoolVar(&from.confirm, "confirm", false, "do what is printed without it")
	restore.Flags().BoolVar(&from.lost, "lost", false, "nothing was saved: give every account that waits the whole wait from now")
	restore.Flags().StringArrayVar(&from.erased, "erased", nil, "with --lost, the GRN of an account known to have been erased (repeatable)")
	restore.Flags().StringArrayVar(&from.owners, "owner", nil, "who is to own an organization printed as without an owner, <organization GRN>=<user GRN> (repeatable)")
	cmd.AddCommand(&cobra.Command{
		Use:   "save <file>",
		Short: "Write what a database says of the deletions to a new file, before a backup replaces it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(orgchange.ByGaram(cmd.Context()))
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			return saveDeletions(cmd, accountpg.New(pool, nil), args[0])
		},
	}, restore)
	return cmd
}

// saveDeletions writes the ledger to a new file that its owner alone reads.
func saveDeletions(cmd *cobra.Command, accounts account.Restorer, path string) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errorx.Wrap(err, "make the file", errorx.KindInvalidArgument)
	}
	defer func() {
		if err = errors.Join(err, file.Close()); err != nil {
			err = errors.Join(err, os.Remove(path))
		}
	}()
	ledger, err := accounts.Save(cmd.Context(), envOr(envIdentityIssuer, ""))
	if err != nil {
		return err
	}
	if err := json.NewEncoder(file).Encode(ledger); err != nil {
		return errorx.Wrap(err, "write the file", errorx.KindInternal)
	}
	if err := file.Sync(); err != nil {
		return errorx.Wrap(err, "write the file", errorx.KindInternal)
	}
	cmd.Printf("saved %s: %d accounts wait, %d organizations\n", ledger.SavedAt.Format(time.RFC3339), len(ledger.Waiting), len(ledger.Organizations))
	return nil
}

type restoreFlags struct {
	confirm, lost  bool
	erased, owners []string
}

// plan is what restoring from would do to db: what the file args names
// says, or what is assumed where nothing was saved.
func (from restoreFlags) plan(args []string, db account.Restored) (account.Plan, error) {
	owners := map[string][]string{}
	for _, o := range from.owners {
		organization, person, ok := strings.Cut(o, "=")
		if !ok {
			return account.Plan{}, errorx.New(errorx.KindInvalidArgument, "--owner is <organization GRN>=<user GRN>")
		}
		owners[organization] = append(owners[organization], person)
	}
	if from.lost {
		return account.PlanLost(db, from.erased, owners)
	}
	file, err := os.Open(args[0])
	if err != nil {
		return account.Plan{}, errorx.Wrap(err, "open the file", errorx.KindInvalidArgument)
	}
	defer func() { _ = file.Close() }()
	ledger, err := account.ReadLedger(file)
	if err != nil {
		return account.Plan{}, err
	}
	return ledger.Plan(db, owners)
}

// restoreDeletions prints what restoring does and, confirmed, does it and
// prints what became of it. It answers an error where an account that is
// due is left.
func restoreDeletions(cmd *cobra.Command, accounts account.Restorer, args []string, from restoreFlags) error {
	db, err := accounts.Restored(cmd.Context(), envOr(envIdentityIssuer, ""))
	if err != nil {
		return err
	}
	plan, err := from.plan(args, db)
	if err != nil {
		return err
	}
	printPlan(cmd, db, plan)
	if !from.confirm {
		cmd.Println("nothing was changed: --confirm does this")
		return nil
	}
	erased, left, err := account.Restore(cmd.Context(), accounts, plan)
	if err != nil {
		return err
	}
	cmd.Printf("done: %d organizations deleted, %d accounts erased, %d left\n", len(plan.Delete), erased, len(left))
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

func printPlan(cmd *cobra.Command, db account.Restored, p account.Plan) {
	cmd.Printf("this database: %d accounts, %d organizations, of %q\n", len(db.Accounts), len(db.Organizations), db.Environment)
	cmd.Printf("delete %d organizations, which were deleted after the backup\n", len(p.Delete))
	for _, o := range p.Delete {
		cmd.Printf("  %s, made %s\n", o.GRN, o.CreatedAt.Format(time.RFC3339))
	}
	cmd.Printf("erase %d accounts\n", len(p.Erase))
	for _, w := range p.Erase {
		cmd.Printf("  %s\n", w.Account)
	}
	cmd.Printf("cut off %d accounts until their date\n", len(p.Wait))
	for _, w := range p.Wait {
		cmd.Printf("  %s, until %s\n", w.Account, w.DueAt.Format(time.RFC3339))
	}
	cmd.Printf("keep %d accounts, whose deletion was taken back\n", len(p.Keep))
	for _, who := range p.Keep {
		cmd.Printf("  %s\n", who)
	}
	cmd.Printf("hand %d organizations over\n", len(p.HandOver))
	for _, o := range p.HandOver {
		cmd.Printf("  %s to %s\n", o.GRN, strings.Join(o.Owners, ", "))
	}
	cmd.Printf("leave %d organizations without an owner, until --owner names one\n", len(p.Ownerless))
	for _, o := range p.Ownerless {
		cmd.Printf("  %s: %s\n", o.Organization, o.Why)
	}
	cmd.Println("end every sign-in, of bots too, and take every app connection")
}
