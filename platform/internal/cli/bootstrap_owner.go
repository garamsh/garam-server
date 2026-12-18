package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authdb "github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgdb "github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/user"
	userdb "github.com/garamsh/garam-server/platform/internal/user/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// bootstrapLockKey is the Postgres advisory lock that serializes
// `garam bootstrap-owner` runs, so two of them cannot both find the
// database empty. It is transaction-scoped and goes with the run's one
// transaction.
const bootstrapLockKey int64 = 0x6761_7261_6d01

// ErrDatabaseNotEmpty refuses a bootstrap against a database that
// already holds a user. The command is the way in for a database that
// has none, and a second account is invited, never bootstrapped.
var ErrDatabaseNotEmpty = errorx.New(errorx.KindFailedPrecondition,
	"the database already holds a user; bootstrap-owner only creates the first account")

// newBootstrapOwnerCommand constructs `garam bootstrap-owner`: the one
// path to the first account of an empty database (ADR-0239). It runs
// where `migrate` runs, with the database's own credentials, so what
// authorizes it is access to the database and no token.
func newBootstrapOwnerCommand() *cobra.Command {
	var username, orgName string
	cmd := &cobra.Command{
		Use:   "bootstrap-owner",
		Short: "Create the first account, with a password, as the owner of a new organization",
		Long: "Create the first account of an empty database: a local account " +
			"with a password, who owns a new organization. It refuses a " +
			"database that already holds a user.\n\n" +
			"The password is read from the first line of standard input and " +
			"is never an argument, so it reaches neither a process list nor a shell history.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			password, err := readPasswordLine(cmd.InOrStdin())
			if err != nil {
				return err
			}
			defaultCluster, err := defaultClusterOn()
			if err != nil {
				return err
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			orgGRN, err := bootstrapOwner(cmd.Context(), pool, username, orgName, authn.Password(password), defaultCluster)
			if err != nil {
				return err
			}
			cmd.Printf("first owner %q created; organization %s\n", username, orgGRN)
			return nil
		},
	}
	cmd.Flags().StringVar(&username, "username", "", "username of the first account (lowercase letters, digits and '-')")
	cmd.Flags().StringVar(&orgName, "org-name", "", "name of the organization the account owns")
	_ = cmd.MarkFlagRequired("username")
	_ = cmd.MarkFlagRequired("org-name")
	return cmd
}

// readPasswordLine reads the password from the first line of r.
func readPasswordLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", errorx.New(errorx.KindInvalidArgument, "the password is read from standard input, one line")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// bootstrapOwner creates the first user, its credential, an
// organization and the user's owner membership, and returns the
// organization in one transaction. Every refusal comes before the
// first write, and a failure or a crash after it rolls the whole run
// back, so no half-made account stays behind to lock out the next run.
func bootstrapOwner(ctx context.Context, pool *pgxpool.Pool, username, orgName string, password authn.Password, defaultCluster bool) (grn.GRN, error) {
	if strings.TrimSpace(orgName) == "" {
		return grn.GRN{}, errorx.New(errorx.KindInvalidArgument, "org-name is required")
	}
	g, err := api.LocalUserGRN(username)
	if err != nil {
		return grn.GRN{}, err
	}
	verifier, err := authn.NewVerifier(password)
	if err != nil {
		return grn.GRN{}, err
	}

	id, err := newOrgID()
	if err != nil {
		return grn.GRN{}, err
	}
	orgGRN := grn.Org(id)
	u := user.New(g, username)

	// One transaction holds the lock, the emptiness check and every
	// write, so a crash or a dropped connection leaves nothing behind
	// and the next run finds the database as it was. The lock is
	// transaction-scoped: it is released with the transaction, and it
	// holds behind a transaction-mode pooler, which would hand a
	// session-scoped lock and the check to different server sessions.
	tx, err := pool.Begin(ctx)
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "postgres", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bootstrapLockKey); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "bootstrap lock", errorx.KindUnavailable)
	}
	var held bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&held); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "users", errorx.KindUnavailable)
	}
	if held {
		return grn.GRN{}, ErrDatabaseNotEmpty
	}
	prefs, err := json.Marshal(u.Preferences)
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "user preferences", errorx.KindInternal)
	}
	now := pgxtype.Timestamptz(time.Now().UTC())
	if err := userdb.New(tx).CreateUser(ctx, userdb.CreateUserParams{
		Grn: g.String(), Nickname: u.Nickname, Policies: []string{}, Preferences: prefs,
		CreatedAt: pgxtype.Timestamptz(u.CreatedAt), UpdatedAt: pgxtype.Timestamptz(u.UpdatedAt),
	}); err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "create user", nil, nil)
	}
	if err := authdb.New(tx).CreatePasswordCredential(ctx, authdb.CreatePasswordCredentialParams{
		UserGrn: g.String(), Verifier: string(verifier), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "create password credential", nil, nil)
	}
	o := org.NewOrganization(orgGRN, orgName)
	q := orgdb.New(tx)
	if err := q.CreateOrg(ctx, orgdb.CreateOrgParams{
		Grn: o.GRN.String(), Name: o.Name,
		CreatedAt: pgxtype.Timestamptz(o.CreatedAt), UpdatedAt: pgxtype.Timestamptz(o.UpdatedAt),
		DefaultCluster: defaultCluster,
	}); err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "create org", nil, nil)
	}
	if err := q.AddOrgMember(ctx, orgdb.AddOrgMemberParams{
		OrgGrn: orgGRN.String(), UserGrn: g.String(), Role: string(org.RoleOwner), CreatedAt: now,
	}); err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "add owner", nil, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "commit", errorx.KindUnavailable)
	}
	return orgGRN, nil
}

// newOrgID draws the identifier of the organization, as the API does
// for one a signed-in user creates.
func newOrgID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", errorx.Wrap(err, "organization id")
	}
	return hex.EncodeToString(b), nil
}
