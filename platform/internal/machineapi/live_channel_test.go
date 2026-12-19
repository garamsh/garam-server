package machineapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/livechannel"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
)

// TestLiveChannel_RefusesARequestNoInstanceAuthenticated holds the
// channel route to v1alpha1's AUTH-2 (garam root ADR-0338): a request
// the machine listener authenticated as no instance opens no channel.
func TestLiveChannel_RefusesARequestNoInstanceAuthenticated(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(machineapi.ChannelRoute, machineapi.LiveChannel(livechannel.NewHub(nil, "https://10.0.0.1:8445", nil)))
	req := httptest.NewRequest(http.MethodGet, v1alpha2.ChannelPath, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Protocol", v1alpha2.Subprotocol)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, rec.Header().Get("Upgrade"))
}
