package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// An IPv6 network has many addresses, so what one hands in without a
// session is bounded for the network too.
func TestLeaveRemote_ANetworkHasABoundOfItsOwn(t *testing.T) {
	s := (&Server{}).WithRemoteDevices(nil, RemoteStreams{})
	leave := func(address string) int {
		r := httptest.NewRequest(http.MethodPost, "/v1/remote/leavings",
			strings.NewReader(`{"document":"no","signature":"no"}`))
		r.RemoteAddr = "[" + address + "]:1234"
		w := httptest.NewRecorder()
		s.LeaveRemote(w, r)
		return w.Code
	}
	for i := range LeavingsAMinuteANetwork {
		assert.Equal(t, http.StatusNoContent, leave(fmt.Sprintf("2001:db8:1:%x::1", i<<8)), i)
	}
	assert.Equal(t, http.StatusTooManyRequests, leave("2001:db8:1:ff00::1"))
	assert.Equal(t, http.StatusNoContent, leave("2001:db8:2::1"), "another network")
}
