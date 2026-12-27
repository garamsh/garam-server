package device

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam/lib/remote"
)

func TestFitting_OneReadHoldsSoManyCharactersAsSent(t *testing.T) {
	// 3 bytes are 4 characters, so each part's share is exact.
	envelope := func(chars int) remote.Envelope {
		return remote.Envelope{Head: make([]byte, 3), Signature: make([]byte, 3),
			Ciphertext: make([]byte, (chars-8)/4*3)}
	}
	half := envelope(readCharsAtMost / 2)

	assert.Equal(t, 0, fitting(nil))
	assert.Equal(t, 2, fitting([]remote.Envelope{half, half}), "exactly the bound")
	assert.Equal(t, 2, fitting([]remote.Envelope{half, half, envelope(12)}), "one past it")
	assert.Equal(t, 1, fitting([]remote.Envelope{half, envelope(readCharsAtMost/2 + 4), envelope(12)}),
		"none after the one that does not fit")
}
