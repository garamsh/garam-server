package machineapi

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam/lib/errorx"
)

// ConfineApps refuses an app's instance's request to every route of
// this specification its app's record does not list among its machine
// operations, before its handler runs (ADR-0192 decision 7). It reads
// the reach the token resolved with and never which app or kind the
// caller is: another kind of token resolves with a reach that confines
// nothing. The app system's own routes on this router, the assertion
// exchange, carry no token, so none is refused here.
func ConfineApps(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := machine.IdentityOf(r)
		if ok && !identity.Reach().Allows(r.Pattern) {
			writeError(w, errorx.New(errorx.KindPermissionDenied, "the caller's app does not reach this route"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
