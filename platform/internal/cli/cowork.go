package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/document/blob"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
	"github.com/garamsh/garam-server/platform/internal/message/transit"
	"github.com/garamsh/garam/lib/errorx"
)

// newCoworkCommand is the deployment's say over how the Cowork is
// sealed (ADR-0356 decisions 7 and 11, ADR-0379). It takes the database
// and the root key serve api takes, and shows no title, text or key.
func newCoworkCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "cowork", Short: "Show and change how the Cowork is sealed and keeps files"}
	status := &cobra.Command{
		Use:   "status",
		Short: "Count the rows left in plaintext, and list the space keys and those that do not open",
		Args:  cobra.NoArgs,
		RunE:  withCowork(coworkStatus),
	}
	unseal := &cobra.Command{
		Use:   "unseal",
		Short: "Write every sealed row back in plaintext, before going back a release",
		Long: "Write every sealed row back in plaintext, so that the release " +
			"before the sealing can serve it and migration 000186 can be " +
			"taken back. A file in the store of files stays sealed, and that " +
			"release does not know it.\n\n" +
			"Stop every `garam serve api` first: one that runs seals what it " +
			"writes, and seals the rest again once this ends.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			if err := store.Unseal(ctx); err != nil {
				return err
			}
			_, err := fmt.Fprintln(out, "every cowork row but those of files in the store is in plaintext")
			return err
		}),
	}
	var owner string
	rotate := &cobra.Command{
		Use:   "rotate",
		Short: "Give the space keys a new version, which serve api seals the rows again under",
		Args:  cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			return coworkRotate(ctx, out, store, owner)
		}),
	}
	rotate.Flags().StringVar(&owner, "owner", "", "the GRN of the one organization or person whose key is rotated (default: every one)")
	rewrap := &cobra.Command{
		Use:   "rewrap",
		Short: "Wrap every space key under the root key's latest version, after it was rotated",
		Args:  cobra.NoArgs,
		RunE:  withCowork(coworkRewrap),
	}
	cmd.AddCommand(status, unseal, rotate, rewrap, newCoworkFilesCommand())
	return cmd
}

// sweptAge is how old an object no row names is before the sweep takes
// it: an upload under way, and a database a little behind the store, have
// younger ones.
const sweptAge = 7 * 24 * time.Hour

// newCoworkFilesCommand looks after the store of Cowork files
// (ADR-0385 decision 6).
func newCoworkFilesCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "files", Short: "Look after the store of Cowork files"}
	var remove bool
	sweep := &cobra.Command{
		Use:   "sweep",
		Short: "List the objects of the store that no row names, and delete them when told",
		Long: "List the objects under this deployment's prefix that no row of " +
			"its database names and that are older than 7 days. Nothing is " +
			"deleted without --delete.\n\n" +
			"A database restored from an earlier time, and a prefix another " +
			"deployment writes under, make objects in use look unknown: read " +
			"the list before deleting. It takes the settings of the store " +
			"that serve api takes.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			files, err := coworkFileSettings()
			if err != nil {
				return err
			}
			return coworkSweep(ctx, out, store.WithFiles(documentpg.Files{
				Store: files.Store, FileLimit: files.FileLimit, FilesLimit: files.FilesLimit, Keep: files.Keep,
			}), time.Now().Add(-sweptAge), remove)
		}),
	}
	sweep.Flags().BoolVar(&remove, "delete", false, "delete the objects listed")
	cmd.AddCommand(sweep)
	return cmd
}

func coworkSweep(ctx context.Context, out io.Writer, store *documentpg.Store, before time.Time, remove bool) error {
	found := 0
	err := store.SweepFiles(ctx, before, remove, func(o blob.Object) error {
		found++
		_, err := fmt.Fprintf(out, "%s stored %s\n", o.Name, o.Modified.UTC().Format(time.RFC3339))
		return err
	})
	if err != nil {
		return err
	}
	done := "none deleted, run with --delete to delete them"
	if remove {
		done = "deleted"
	}
	if found == 0 {
		done = "nothing to delete"
	}
	_, err = fmt.Fprintf(out, "%d objects no row names: %s\n", found, done)
	return err
}

// withCowork runs a command over the Cowork's store.
func withCowork(run func(context.Context, io.Writer, *documentpg.Store) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		keys, err := coworkKeys()
		if err != nil {
			return err
		}
		engine, err := yjs.New()
		if err != nil {
			return err
		}
		pool, err := openPool(cmd.Context())
		if err != nil {
			return err
		}
		defer pool.Close()
		return run(cmd.Context(), cmd.OutOrStdout(), documentpg.New(pool, engine, keys))
	}
}

func coworkStatus(ctx context.Context, out io.Writer, store *documentpg.Store) error {
	left, err := store.Unsealed(ctx)
	if err != nil {
		return err
	}
	keys, err := store.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(left)) {
		if _, err := fmt.Fprintf(out, "%s: %d rows in plaintext\n", name, left[name]); err != nil {
			return err
		}
	}
	for _, k := range keys {
		state := "seals new writes"
		switch {
		case k.EmptiedAt != nil:
			state = "holds no row since " + k.EmptiedAt.UTC().Format(time.RFC3339)
		case !k.Latest:
			state = "its rows are being sealed again"
		}
		// The sealing goes past the owner of a key that does not open,
		// and a page under it is not read.
		if err := store.Opens(ctx, k); err != nil {
			state += ", and does not open: " + errorx.KindOf(err).String()
		}
		if _, err := fmt.Fprintf(out, "%s: version %d %s\n", k.Owner, k.Version, state); err != nil {
			return err
		}
	}
	return nil
}

func coworkRotate(ctx context.Context, out io.Writer, store *documentpg.Store, owner string) error {
	keys, err := store.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	rotated := 0
	for _, k := range keys {
		if !k.Latest || (owner != "" && k.Owner != owner) {
			continue
		}
		version, err := store.Rotate(ctx, k)
		if err != nil {
			return err
		}
		rotated++
		if _, err := fmt.Fprintf(out, "%s: version %d seals new writes\n", k.Owner, version); err != nil {
			return err
		}
	}
	if owner != "" && rotated == 0 {
		return errorx.New(errorx.KindNotFound, "cowork: "+owner+" has no space key")
	}
	return nil
}

func coworkRewrap(ctx context.Context, out io.Writer, store *documentpg.Store) error {
	keys, err := store.SpaceKeys(ctx)
	if err != nil {
		return err
	}
	left := 0
	for _, k := range keys {
		err := store.Rewrap(ctx, k)
		if errorx.IsKind(err, errorx.KindDataLoss) {
			left++
			if _, err := fmt.Fprintf(out, "%s: version %d is not rewrapped: %s\n", k.Owner, k.Version, errorx.KindOf(err)); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(out, "rewrapped %d space keys\n", len(keys)-left); err != nil {
		return err
	}
	if left > 0 {
		return errorx.New(errorx.KindDataLoss, fmt.Sprintf("cowork: %d space keys do not open and are left as they were", left))
	}
	return nil
}

// coworkKeys opens the space keys under the root key the deployment
// names: a Transit key, or for development and tests a key file set for
// that alone. A deployment that names neither, or both, does not start.
func coworkKeys() (*seal.Keyring, error) {
	settings, err := transitSettings(envTransitCoworkKey)
	if err != nil {
		return nil, err
	}
	path := envOr(envCoworkDevKeyFile, "")
	if settings != nil {
		if path != "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"GARAM_COWORK_DEV_KEY_FILE is for development and is not set beside GARAM_TRANSIT_ADDR")
		}
		root, err := transit.NewRoot(*settings)
		if err != nil {
			return nil, errorx.Wrap(err, "GARAM_TRANSIT_*")
		}
		return seal.NewKeyring(root), nil
	}
	if path == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_ADDR with GARAM_TRANSIT_COWORK_KEY, or for development GARAM_COWORK_DEV_KEY_FILE, is required: the Cowork is sealed under one of them")
	}
	sealer, err := ca.NewSealerFromKeyFile(path)
	if err != nil {
		return nil, errorx.Wrap(err, string(envCoworkDevKeyFile))
	}
	return seal.NewKeyring(seal.NewFileRoot(sealer)), nil
}

// sealingEvery is how long a plaintext row, or one under an older space
// key, waits for the sealing at most, beside the time a pass takes.
const sealingEvery = time.Minute

// unsealedRows is the gauge of the rows left in plaintext, by table.
type unsealedRows struct{ gauge *prometheus.GaugeVec }

func newUnsealedRows(registry prometheus.Registerer) (*unsealedRows, error) {
	gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "garam_cowork_unsealed_rows",
		Help: "Cowork rows still kept in plaintext, by table.",
	}, []string{"table"})
	if err := registry.Register(gauge); err != nil {
		return nil, errorx.Wrap(err, "register the unsealed rows gauge", errorx.KindInternal)
	}
	return &unsealedRows{gauge: gauge}, nil
}

func (u *unsealedRows) set(left map[string]int64) {
	for table, n := range left {
		u.gauge.WithLabelValues(table).Set(float64(n))
	}
}
