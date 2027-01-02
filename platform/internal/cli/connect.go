package cli

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam/lib/errorx"
)

// IdleInTransactionTimeout ends a session that waits this long between
// two statements of a transaction. A client Node lost mid-transaction
// leaves its backend idle in the transaction, holding its row locks
// until Postgres notices the peer is gone, and the source sets no bound
// on that. 60 s is twice the policy client's 30 s call deadline, so one
// gap between statements covers a call made inside a transaction (the
// feed pass holds `policy_feed` across such calls) plus slack
// (ADR-0178 §The lock a lost Node leaves behind).
const IdleInTransactionTimeout = 60 * time.Second

// A server connection keeps the plan of each statement prepared on it,
// and of the tables and triggers it has met, until it closes. These
// bound what that comes to: how many statements pgx leaves prepared on
// one, and how long one lives, spread so that they do not all reopen
// at once.
const (
	StatementCacheCapacity = 128
	MaxConnLifetime        = 10 * time.Minute
	MaxConnLifetimeJitter  = 5 * time.Minute
)

// idleInTransactionParam is the server setting IdleInTransactionTimeout
// sets, which Postgres reads in milliseconds.
const idleInTransactionParam = "idle_in_transaction_session_timeout"

// PoolConfig is the configuration of the pool databaseURL names, with
// IdleInTransactionTimeout set as a runtime parameter, which pgx sends
// in the startup message of every connection the pool opens, and with
// the bounds on what a connection keeps. A value the URL itself names
// for any of them is the deployment's and is kept.
func PoolConfig(databaseURL string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	if err := boundConnections(cfg, databaseURL); err != nil {
		return nil, err
	}
	if _, set := cfg.ConnConfig.RuntimeParams[idleInTransactionParam]; !set {
		cfg.ConnConfig.RuntimeParams[idleInTransactionParam] =
			strconv.FormatInt(IdleInTransactionTimeout.Milliseconds(), 10)
	}
	// Every time is read in UTC, so that what a company is given of
	// its records does not change with the zone of the server (ADR-0479).
	// The parameter is for the times the database writes into JSON, and
	// the codec for those read into Go.
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.AfterConnect = readInUTC
	// Every connection is told whose writes it carries before it is
	// used (ADR-0473).
	cfg.PrepareConn = orgchange.Prepare
	return cfg, nil
}

// boundConnections sets on cfg each bound databaseURL does not name.
func boundConnections(cfg *pgxpool.Config, databaseURL string) error {
	// pgconn leaves the parameters that pgx and its pool read among the
	// runtime ones, which tells a named one from a default.
	named, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return err
	}
	unnamed := func(param string) bool {
		_, set := named.RuntimeParams[param]
		return !set
	}
	if unnamed("statement_cache_capacity") {
		cfg.ConnConfig.StatementCacheCapacity = StatementCacheCapacity
	}
	if unnamed("pool_max_conn_lifetime") {
		cfg.MaxConnLifetime = MaxConnLifetime
	}
	if unnamed("pool_max_conn_lifetime_jitter") {
		cfg.MaxConnLifetimeJitter = MaxConnLifetimeJitter
	}
	return nil
}

// readInUTC makes conn read each time with a zone in UTC.
func readInUTC(_ context.Context, conn *pgx.Conn) error {
	types := conn.TypeMap()
	one := &pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}}
	types.RegisterType(one)
	types.RegisterType(&pgtype.Type{Name: "_timestamptz", OID: pgtype.TimestamptzArrayOID, Codec: &pgtype.ArrayCodec{ElementType: one}})
	return nil
}

// openPool opens the database GARAM_DATABASE_URL names, refusing a
// command that sets none. A pool that cannot be built is unavailable,
// not the caller's mistake. The caller closes it.
func openPool(ctx context.Context) (*pgxpool.Pool, error) {
	databaseURL := envOr(envDatabaseURL, "")
	if databaseURL == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "GARAM_DATABASE_URL is required")
	}
	cfg, err := PoolConfig(databaseURL)
	if err != nil {
		return nil, errorx.Wrap(err, "postgres", errorx.KindUnavailable)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errorx.Wrap(err, "postgres", errorx.KindUnavailable)
	}
	return pool, nil
}
