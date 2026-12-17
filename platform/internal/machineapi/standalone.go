package machineapi

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam/lib/errorx"
)

// supervisorRoutes is everything a supervisor reaches (ADR-0082,
// ADR-0100): its own identity, the execution routes it holds lifecycle
// authority on, and the mint of its one bot's access tokens. They are the
// router's patterns, so a route added later is outside the set until
// named here.
var supervisorRoutes = map[string]bool{
	http.MethodGet + " /identity":                                          true,
	http.MethodPost + " /bots/{bot}/activations":                           true,
	http.MethodPost + " /bots/{bot}/activations/{activation}/deactivation": true,
	http.MethodPost + " /bots/{bot}/execution/introspection":               true,
	http.MethodPost + " /bots/{bot}/tokens":                                true,
}

// clientAssertionRoute is the router's pattern for the client
// assertion exchange (ADR-0102), which refuses every credential beside
// its assertion itself, in the OAuth error form its caller reads.
const clientAssertionRoute = http.MethodPost + " /oauth/token"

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

// ConfineSupervisors refuses a supervisor's request to any route
// outside supervisorRoutes before its handler runs. It is the one place
// a supervisor's reach is decided: the handlers behind it, the message
// routes included, answer a machine identity without asking which kind
// it is, and a supervisor is no organization-wide sender. It reads the
// route the router matched, so it runs inside the router.
func ConfineSupervisors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := machine.IdentityOf(r)
		if ok && identity.GRN().ServiceType == bot.ServiceTypeSupervisor && !supervisorRoutes[r.Pattern] &&
			r.Pattern != clientAssertionRoute {
			writeError(w, errorx.New(errorx.KindPermissionDenied, "a supervisor reaches its lifecycle routes alone"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
