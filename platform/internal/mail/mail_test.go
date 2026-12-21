package mail_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/mail"
)

func TestParseAddress(t *testing.T) {
	got, err := mail.ParseAddress("  Ada@Example.com ")
	require.NoError(t, err)
	assert.Equal(t, "Ada@Example.com", got)

	for _, s := range []string{"", "ada", "Ada <ada@example.com>", "a@b.c, d@e.f", "a@b.c\r\nBcc: x@y.z"} {
		_, err := mail.ParseAddress(s)
		assert.ErrorIs(t, err, mail.ErrAddressInvalid, s)
	}
}

// TestHashOf: one mailbox written in two cases is one Hash, and a
// different mailbox is another.
func TestHashOf(t *testing.T) {
	assert.Equal(t, mail.HashOf("ada@example.com"), mail.HashOf(" Ada@EXAMPLE.com"))
	assert.NotEqual(t, mail.HashOf("ada@example.com"), mail.HashOf("eve@example.com"))
}
