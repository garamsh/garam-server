// Package outside says who writes in a request, for the mark of outside
// words (garam ADR-0481 decision 17, ADR-0475 decisions 4 and 5): what
// somebody of another organization or of none wrote, or what garam cannot
// tell from that. The listener names the writer once it read who calls,
// and the transaction that seals the words hands it to the database,
// whose triggers set the mark.
package outside

import (
	"context"
	"sync/atomic"

	"github.com/garamsh/garam/lib/grn"
)

// Kept is the writer of a pass that writes the words there are again and
// changes none of them, so the mark stays as it is.
const Kept = "kept"

// Garam is the writer of words that are garam's own and hold nobody's.
const Garam = "garam"

type key struct{}

// WithWriter is ctx with a place for who writes in it, nobody named yet.
// What is written before one is named is not known, which is read as
// outside words.
func WithWriter(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, new(atomic.Pointer[string]))
}

// Passing is ctx of a pass that changes no words.
func Passing(ctx context.Context) context.Context {
	ctx = WithWriter(ctx)
	name(ctx, Kept)
	return ctx
}

// ByGaram is ctx of a pass that writes garam's own words.
func ByGaram(ctx context.Context) context.Context {
	ctx = WithWriter(ctx)
	name(ctx, Garam)
	return ctx
}

// ByPerson names a person who writes with their own session.
func ByPerson(ctx context.Context, person grn.GRN) { name(ctx, person.String()) }

// ByRun names the run of a bot that writes, by its ID. Where run is
// empty the bot named none, and who writes is not known.
func ByRun(ctx context.Context, run string) { name(ctx, run) }

func name(ctx context.Context, writer string) {
	if at, ok := ctx.Value(key{}).(*atomic.Pointer[string]); ok {
		at.Store(&writer)
	}
}

// Writer is who writes in ctx, empty where that is not known: [Kept],
// [Garam], a person's GRN or a run's ID.
func Writer(ctx context.Context) string {
	if at, ok := ctx.Value(key{}).(*atomic.Pointer[string]); ok {
		if writer := at.Load(); writer != nil {
			return *writer
		}
	}
	return ""
}
