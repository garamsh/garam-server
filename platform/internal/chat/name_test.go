package chat_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/naming"
)

func TestName(t *testing.T) {
	got, err := chat.Name("  Release notes  ")
	assert.NoError(t, err)
	assert.Equal(t, "Release notes", got)

	// An empty name takes the name away.
	got, err = chat.Name("  ")
	assert.NoError(t, err)
	assert.Empty(t, got)

	// A name nobody would see, and one that reads another way than it is
	// kept, are refused as any other name is.
	for _, unseen := range []string{"\u200b\u200b", "safe\u202egpj.exe", "a\nb"} {
		_, err = chat.Name(unseen)
		assert.ErrorIs(t, err, naming.ErrUnseen, "%q", unseen)
	}

	_, err = chat.Name(strings.Repeat("a", chat.MaxNameRunes+1))
	assert.ErrorIs(t, err, chat.ErrName)
}
