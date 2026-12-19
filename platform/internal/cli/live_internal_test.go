package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLiveSettings_ServeNothingUnsetAndRefuseHalfASetting holds the
// relay's and the preview's settings (ADR-0347): with none set neither
// process holds a channel or serves a preview, which is garam root
// ADR-0343's "no setting, no preview"; a preview host without the
// relay, a relay address without its peer, and a peer whose SVID files
// are absent or not a whole SPIFFE ID each refuse to start.
func TestLiveSettings_ServeNothingUnsetAndRefuseHalfASetting(t *testing.T) {
	for _, name := range []envName{envLiveRelayAddr, envLiveRelayPeer, envPodIP, envPreviewHost, envSPIFFETrustDomain,
		envSPIFFEBundleFile, envSPIFFECertFile, envSPIFFEKeyFile} {
		t.Setenv(string(name), "")
	}
	live, err := newLivePreview(nil)
	require.NoError(t, err)
	assert.Nil(t, live.calls)
	assert.Empty(t, live.host)
	channel, err := newLiveChannel(nil, nil)
	require.NoError(t, err)
	assert.Nil(t, channel)

	t.Setenv(string(envPreviewHost), "garam.test")
	_, err = newLivePreview(nil)
	assert.ErrorContains(t, err, string(envLiveRelayPeer))
	t.Setenv(string(envPreviewHost), "")

	t.Setenv(string(envLiveRelayAddr), ":8445")
	_, err = newLiveChannel(nil, nil)
	assert.ErrorContains(t, err, string(envLiveRelayPeer))

	t.Setenv(string(envSPIFFETrustDomain), "garam.test")
	t.Setenv(string(envLiveRelayPeer), "spiffe://garam.test/ns/garam/sa/garam-api")
	_, err = newLiveChannel(nil, nil)
	assert.Error(t, err, "no SVID files")
	t.Setenv(string(envLiveRelayPeer), "spiffe://garam.test")
	_, err = newLivePreview(nil)
	assert.Error(t, err, "not a whole SPIFFE ID")
}
