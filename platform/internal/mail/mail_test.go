package mail_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/mail"
)

func TestParseAddress(t *testing.T) {
	got, err := mail.ParseAddress("  Ada@Example.com ")
	require.NoError(t, err)
	assert.Equal(t, "ada@example.com", got.Mailbox())

	for _, s := range []string{"", "ada", "Ada <ada@example.com>", "a@b.c, d@e.f", "a@b.c\r\nBcc: x@y.z",
		// Letters that only look like, or fold to, an ASCII one.
		"victim@gma\u0130l.com", "victim@gmail.com\u212a", "\u212aim@gmail.com", "victim\uff20gmail.com", "\uff56ictim@gmail.com",
		"victim@gm\u0430il.com", "victim@gmail.com\u00a0"} {
		_, err := mail.ParseAddress(s)
		assert.ErrorIs(t, err, mail.ErrAddressInvalid, s)
	}
}

// TestHashOf: one mailbox written in two cases is one Hash, and a
// different mailbox is another.
func TestHashOf(t *testing.T) {
	assert.Equal(t, mail.HashOf(address(t, "ada@example.com")), mail.HashOf(address(t, " Ada@EXAMPLE.com")))
	assert.NotEqual(t, mail.HashOf(address(t, "ada@example.com")), mail.HashOf(address(t, "eve@example.com")))
}

// TestCountedAs: what stands after a `+` is left out for counting, and
// for counting alone.
func TestCountedAs(t *testing.T) {
	whole := address(t, "ada@example.com")
	for _, tagged := range []string{"ada+1@example.com", "ada+1+2@example.com", "ADA+@example.com"} {
		assert.Equal(t, mail.HashOf(whole), mail.CountedAs(address(t, tagged)), tagged)
		assert.NotEqual(t, mail.HashOf(whole), mail.HashOf(address(t, tagged)), tagged)
	}
	for _, other := range []string{"ad+a@example.com", "ada@example.org"} {
		assert.NotEqual(t, mail.HashOf(whole), mail.CountedAs(address(t, other)), other)
	}
}

// TestAddress_RendersAsAMark: no way of printing one shows it.
func TestAddress_RendersAsAMark(t *testing.T) {
	a := address(t, "ada@example.com")
	encoded, err := json.Marshal(map[string]any{"to": a})
	require.NoError(t, err)
	var logged strings.Builder
	slog.New(slog.NewTextHandler(&logged, nil)).Info("sent", "to", a, "all", mail.Message{To: a})
	for _, shown := range []string{fmt.Sprint(a), fmt.Sprintf("%v %+v %#v %s %q", a, a, a, a, a), string(encoded), logged.String()} {
		assert.NotContains(t, shown, "ada")
	}
}

func address(t *testing.T, s string) mail.Address {
	t.Helper()
	a, err := mail.ParseAddress(s)
	require.NoError(t, err)
	return a
}
