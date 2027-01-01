package api_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/botlook"
)

// drawnLooks are the looks that stand at an address each.
type drawnLooks map[string]botlook.Look

var errLooks = errors.New("the looks are not read")

func (l drawnLooks) PictureAt(_ context.Context, id []byte) (botlook.Look, bool, error) {
	if l == nil {
		return botlook.Look{}, false, errLooks
	}
	look, ok := l[hex.EncodeToString(id)]
	return look, ok, nil
}

// TestSlackPicture_IsDrawnAtItsAddressAlone reads the picture where it is,
// and nothing at an address that is not one, or of none that is there.
func TestSlackPicture_IsDrawnAtItsAddressAlone(t *testing.T) {
	at := strings.Repeat("0f", 16)
	get := func(looks drawnLooks, address string) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		mux.Handle(api.SlackPictureRoute, api.SlackPicture(looks))
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/slack/pictures/"+address, nil))
		return out
	}
	kept := drawnLooks{at: {Color: "rose", Face: "glasses"}}

	out := get(kept, at)
	require.Equal(t, http.StatusOK, out.Code)
	assert.Equal(t, "image/png", out.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, out.Header().Get("Cache-Control"), "immutable")
	_, err := png.Decode(bytes.NewReader(out.Body.Bytes()))
	assert.NoError(t, err)

	for name, address := range map[string]string{
		"another": strings.Repeat("f0", 16), "short": at[:30], "long": at + "0f", "no number": strings.Repeat("zz", 16),
	} {
		out := get(kept, address)
		assert.Equal(t, http.StatusNotFound, out.Code, name)
		assert.Empty(t, out.Body.String(), name)
	}
	assert.Equal(t, http.StatusServiceUnavailable, get(nil, at).Code)
}
