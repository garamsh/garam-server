package api

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"golang.org/x/sync/errgroup"

	"github.com/garamsh/garam/lib/errorx"
)

// sideBySide runs the reads of one request that do not rest on each
// other at once, and answers the first that failed. The rest are then
// cancelled. A panic is that read's failure: each runs outside the
// goroutine RecoverPanics covers, where one would end the process.
func sideBySide(r *http.Request, reads ...func(*http.Request) error) error {
	g, ctx := errgroup.WithContext(r.Context())
	for _, read := range reads {
		g.Go(func() (err error) {
			defer func() {
				if v := recover(); v != nil {
					err = errorx.New(errorx.KindInternal, fmt.Sprintf("panic: %v\n%s", v, debug.Stack()))
				}
			}()
			return read(r.WithContext(ctx))
		})
	}
	return g.Wait()
}
