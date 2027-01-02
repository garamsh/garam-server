package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
)

// A domain of look-alike letters is told by its ASCII form, which is
// there only where it differs.
func TestEmailMailbox_CarriesTheASCIIFormOfAnotherScript(t *testing.T) {
	// The first letter is Cyrillic.
	got := emailMailbox(letter.Address{Address: "kim@\u0430pple.test"})
	require.NotNil(t, got.Ascii)
	assert.Equal(t, "kim@xn--pple-43d.test", *got.Ascii)

	for _, plain := range []string{"kim@apple.test", "Kim@Apple.Test", "kim@xn--pple-43d.test", "nobody"} {
		assert.Nil(t, emailMailbox(letter.Address{Address: plain}).Ascii, plain)
	}
}
