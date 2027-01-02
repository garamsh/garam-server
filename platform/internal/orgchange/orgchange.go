// Package orgchange carries who is making a change to an organization
// from the request, or from garam's own work, to the database, whose
// triggers write it into org_changes in the change's transaction
// (ADR-0473 decision 9).
package orgchange

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/garamsh/garam/lib/errorx"
)

// The kinds of actor a row of org_changes names. One nobody set is
// recorded as unknown.
const (
	Person = "person"
	Bot    = "bot"
	Garam  = "garam"
)

// Act is what the database is told of the writes made under a context.
type Act struct {
	// Operation is the operationId of the request, and Kind the kind
	// of line its rows are. Both are empty for garam's own work.
	Operation string `json:"operation,omitempty"`
	Kind      string `json:"kind,omitempty"`
	// Tables are the tables whose rows the operation changes; a write
	// to another is not recorded.
	Tables []string `json:"tables,omitempty"`
	// Org is the organization the route names, for a table whose rows
	// do not.
	Org string `json:"org,omitempty"`
	// Item is what the route names, where the rows written are of
	// something else than it, as a bot's declarations are.
	Item      string   `json:"item,omitempty"`
	Actor     string   `json:"actor,omitempty"`
	ActorKind string   `json:"actorKind,omitempty"`
	Owner     string   `json:"owner,omitempty"`
	Session   string   `json:"session,omitempty"`
	Request   string   `json:"request,omitempty"`
	Changed   []string `json:"changed,omitempty"`
	// Number is the number [Numbering.Taken] drew for the row the
	// request records next, 0 for none.
	Number int64 `json:"number,omitempty"`
	// Undoes is the row this request does the reverse of, 0 for none.
	Undoes int64 `json:"undoes,omitempty"`
}

// cell holds an Act that is filled in while its context is in use: who
// the caller is, is known only once a handler has authenticated them.
type cell struct {
	mu  sync.Mutex
	act Act
}

type key struct{}

// ChangedSince reports whether err is the database refusing a write
// because what it undoes was changed since, under the state
// org_change_undoing raises (migration 000312).
func ChangedSince(err error) bool {
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.Code == "GA001"
}

// With returns a context whose writes are recorded as act.
func With(ctx context.Context, act Act) context.Context {
	return context.WithValue(ctx, key{}, &cell{act: act})
}

// ByGaram returns a context for garam's own work.
func ByGaram(ctx context.Context) context.Context {
	return With(ctx, Act{ActorKind: Garam})
}

// By names who is acting under ctx, where [With] made it.
func By(ctx context.Context, kind, actor, session string) {
	if c, ok := ctx.Value(key{}).(*cell); ok {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.act.ActorKind, c.act.Actor, c.act.Owner, c.act.Session = kind, actor, "", session
	}
}

// Requested reports whether ctx's writes are those of a request's
// operation, for a store that writes its line itself.
func Requested(ctx context.Context) bool {
	c, ok := ctx.Value(key{}).(*cell)
	if !ok {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.act.Operation != ""
}

// ByBot names a bot as who is acting under ctx, and its owner.
func ByBot(ctx context.Context, bot, owner string) {
	if c, ok := ctx.Value(key{}).(*cell); ok {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.act.ActorKind, c.act.Actor, c.act.Owner, c.act.Session = Bot, bot, owner, ""
	}
}

// setting is the value of the database setting for ctx, empty where
// ctx says nothing.
func setting(ctx context.Context) (string, error) {
	c, ok := ctx.Value(key{}).(*cell)
	if !ok {
		return "", nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	b, err := json.Marshal(c.act)
	if err != nil {
		return "", errorx.Wrap(err, "encode who is changing", errorx.KindInternal)
	}
	return string(b), nil
}

// marked is the key of a connection's custom data that says its
// setting is not empty.
const marked = "garam.change"

// Prepare sets conn's garam.change to what ctx says, as a pool's
// PrepareConn. A connection nothing was set on costs a context that
// says nothing no round trip.
func Prepare(ctx context.Context, conn *pgx.Conn) (bool, error) {
	value, err := setting(ctx)
	if err != nil {
		return false, err
	}
	data := conn.PgConn().CustomData()
	if value == "" && data[marked] == nil {
		return true, nil
	}
	if _, err := conn.Exec(ctx, "SELECT set_config('garam.change', $1, false)", value); err != nil {
		return false, errorx.Wrap(err, "set who is changing", errorx.KindUnavailable)
	}
	if value == "" {
		delete(data, marked)
	} else {
		data[marked] = true
	}
	return true, nil
}

// Record writes the row of a change that writes no table of the
// platform's: the request's operation and actor are ctx's.
type Record func(ctx context.Context, org, kind, item string) error
