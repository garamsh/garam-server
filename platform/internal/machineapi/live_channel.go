package machineapi

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/livechannel"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
)

// ChannelRoute is the live channel's route on the machine listener
// (cluster-connection v1alpha2 CH-1), the operation an app's instance
// must reach to open it.
const ChannelRoute = http.MethodGet + " " + v1alpha2.ChannelPath

// LiveChannel serves the channel a cluster's connector opens (garam
// root ADR-0338): an instance whose app reaches the route is
// authenticated as v1alpha1's AUTH-2 says, and its channel is held in
// hub under its record until it ends (ADR-0346). It is registered on
// the mux as ChannelRoute, with no wrapping that hides the connection's
// Hijacker.
func LiveChannel(hub *livechannel.Hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record, ok := connectedInstance(w, r, true)
		if !ok {
			return
		}
		v1alpha2.Accept(w, r, func(peer *v1alpha2.Peer) {
			hub.Serve(r.Context(), record.String(), peer)
		})
	})
}
