package api

import (
	"net/http"

	"golang.org/x/sync/errgroup"
)

// sideBySide runs the reads of one request that do not rest on each
// other at once, and answers the first that failed. The rest are then
// cancelled.
func sideBySide(r *http.Request, reads ...func(*http.Request) error) error {
	g, ctx := errgroup.WithContext(r.Context())
	for _, read := range reads {
		g.Go(func() error { return read(r.WithContext(ctx)) })
	}
	return g.Wait()
}
