package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/ca"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
	"github.com/garamsh/garam-server/platform/internal/message/transit"
	"github.com/garamsh/garam-server/platform/internal/seal"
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
	var messages, words bool
	unseal := &cobra.Command{
		Use:   "unseal",
		Short: "Write every sealed row back in plaintext, before going back a release",
		Long: "Write every sealed row back in plaintext, so that the release " +
			"before the sealing can serve it and migration 000186 can be " +
			"taken back. A file in the store of files stays sealed, and that " +
			"release does not know it.\n\n" +
			"Stop every `garam serve api` first: one that runs seals what it " +
			"writes, and seals the rest again once this ends.\n\n" +
			"With --messages only what people and bots write to one another " +
			"is written back, for the release that seals the Cowork and not " +
			"it. Stop every `garam serve machine` too then.\n\n" +
			"With --words only what bots are told and the words of an " +
			"order are, for the release that keeps them in plaintext. Every " +
			"server runs with GARAM_SEAL_WORDS off from then on, and every " +
			"`garam serve machine` is stopped too while this runs.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			if messages {
				if err := store.UnsealMessages(ctx); err != nil {
					return err
				}
				_, err := fmt.Fprintln(out, "every message is in plaintext")
				return err
			}
			if words {
				if err := store.UnsealWords(ctx); err != nil {
					return err
				}
				_, err := fmt.Fprintln(out, "what bots are told and every order's words are in plaintext")
				return err
			}
			if err := store.Unseal(ctx); err != nil {
				return err
			}
			_, err := fmt.Fprintln(out, "every cowork row but those of files in the store is in plaintext; tasks have no plaintext form and are left sealed")
			return err
		}),
	}
	unseal.Flags().BoolVar(&messages, "messages", false, "write back only what people and bots write to one another")
	unseal.Flags().BoolVar(&words, "words", false, "write back only what bots are told and the words of an order")
	unseal.MarkFlagsMutuallyExclusive("messages", "words")
	sealAll := &cobra.Command{
		Use:   "seal",
		Short: "Seal every row in plaintext, without serving anything",
		Long: "Make the one pass serve api makes at its start with the sealing " +
			"on, for an upgrade that checks what it did before anybody is " +
			"served. Every process that writes the rows is stopped meanwhile. " +
			"What bots are told and orders say is left while " +
			"GARAM_SEAL_WORDS is off. " +
			"garam cowork check then says how each table stands.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			if err := store.Seal(ctx); err != nil {
				return err
			}
			_, err := fmt.Fprintln(out, "the pass is over")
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
	cmd.AddCommand(status, newCoworkCheckCommand(), sealAll, unseal, rotate, rewrap, newCoworkFilesCommand())
	return cmd
}

// newCoworkCheckCommand reads every sealed row back.
func newCoworkCheckCommand() *cobra.Command {
	var count bool
	var before string
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:   "check",
		Short: "Open every sealed row, and fail where one is in plaintext, does not open or is gone",
		Long: "Open every sealed row and count, by table, the rows, those in " +
			"plaintext and those that do not open. It ends with an error " +
			"where there is any of the last two, and changes nothing. No " +
			"title, text or key is shown.\n\n" +
			"--count only counts the rows, over the schema of an earlier " +
			"release too, and prints them on one line. Given to --before of a " +
			"later check, that line has it end with an error where a table of " +
			"what people and bots write to one another holds fewer, or is not " +
			"in it. The Cowork's are printed beside theirs and compared by " +
			"nobody, since rows of it go by themselves.",
		Args: cobra.NoArgs,
		RunE: withCowork(func(ctx context.Context, out io.Writer, store *documentpg.Store) error {
			if count {
				return coworkCount(ctx, out, store)
			}
			if !cmd.Flags().Changed("before") {
				return coworkCheck(ctx, out, store, nil)
			}
			counted, err := parseCounts(before)
			if err != nil {
				return err
			}
			return coworkCheck(ctx, out, store, counted)
		}),
	}
	cmd.Flags().BoolVar(&count, "count", false, "print how many rows each table holds, and open none")
	cmd.Flags().StringVar(&before, "before", "", "the line --count printed earlier")
	cmd.MarkFlagsMutuallyExclusive("count", "before")
	return cmd
}

func coworkCount(ctx context.Context, out io.Writer, store *documentpg.Store) error {
	rows, err := store.Rows(ctx)
	if err != nil {
		return err
	}
	line := make([]string, 0, len(rows))
	for _, table := range slices.Sorted(maps.Keys(rows)) {
		line = append(line, fmt.Sprintf("%s=%d", table, rows[table]))
	}
	_, err = fmt.Fprintln(out, strings.Join(line, ","))
	return err
}

// parseCounts reads the line coworkCount prints.
func parseCounts(line string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, part := range strings.Split(strings.TrimSpace(line), ",") {
		table, number, _ := strings.Cut(part, "=")
		n, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "cowork: --before is not a line `garam cowork check --count` printed")
		}
		out[table] = n
	}
	return out, nil
}

// coworkCheck prints how each table stands. before is how many rows each
// held, nil where nobody counted.
func coworkCheck(ctx context.Context, out io.Writer, store *documentpg.Store, before map[string]int64) error {
	tables, err := store.Check(ctx)
	if err != nil {
		return err
	}
	failed := 0
	for _, t := range tables {
		was, counted := before[t.Table]
		delete(before, t.Table)
		line := fmt.Sprintf("%s: %d rows, %d in plaintext, %d do not open", t.Table, t.Rows, t.Plain, t.Unopened)
		fewer := t.Message && t.Rows < was
		switch {
		case counted:
			line += fmt.Sprintf(", %d before", was)
		case before != nil:
			line += ", not counted before"
			fewer = t.Message
		}
		if t.Plain > 0 || t.Unopened > 0 || fewer {
			failed++
			line += ": FAILED"
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	if len(before) > 0 {
		return errorx.New(errorx.KindInvalidArgument,
			"cowork: --before names tables that are not sealed: "+strings.Join(slices.Sorted(maps.Keys(before)), ", "))
	}
	if failed > 0 {
		return errorx.New(errorx.KindFailedPrecondition, fmt.Sprintf("cowork: %d tables are not as they should be", failed))
	}
	return nil
}

// sweptAge is how old an object no row names is before the sweep takes
// it: an upload under way, and a database a little behind the store, have
// younger ones.
const sweptAge = 7 * 24 * time.Hour

// newCoworkFilesCommand looks after the store of Cowork files
// (ADR-0385 decision 6).
func newCoworkFilesCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "files", Short: "Look after the store of Cowork files and photos"}
	var remove bool
	sweep := &cobra.Command{
		Use:   "sweep",
		Short: "List the objects of the store that no row names, and delete them when told",
		Long: "List the objects under this deployment's prefix that no row of " +
			"its database names, photos' included, and that are older than " +
			"7 days. Nothing is " +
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
	words, err := store.Left(ctx)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(words)) {
		if _, err := fmt.Fprintf(out, "%s: %d rows in plaintext, of what bots are told and orders say, left while GARAM_SEAL_WORDS is off\n", name, words[name]); err != nil {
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
	words, err := envBool(envSealWords, "false")
	if err != nil {
		return nil, err
	}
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
		return seal.NewKeyring(root).SealingWords(words), nil
	}
	if path == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_ADDR with GARAM_TRANSIT_COWORK_KEY, or for development GARAM_COWORK_DEV_KEY_FILE, is required: the Cowork is sealed under one of them")
	}
	sealer, err := ca.NewSealerFromKeyFile(path)
	if err != nil {
		return nil, errorx.Wrap(err, string(envCoworkDevKeyFile))
	}
	return seal.NewKeyring(seal.NewFileRoot(sealer)).SealingWords(words), nil
}

// sealingEvery is how long a plaintext row, or one under an older space
// key, waits for the sealing at most, beside the time a pass takes.
const sealingEvery = time.Minute

// unsealedRows is the gauge of the rows left in plaintext, by table.
type unsealedRows struct{ gauge *prometheus.GaugeVec }

func newUnsealedRows(registry prometheus.Registerer) (*unsealedRows, error) {
	gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "garam_cowork_unsealed_rows",
		Help: "Rows still kept in plaintext that the sealing takes, by table.",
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
