package chat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chat"
)

// A reader cuts an output at its cut's place, which lies within it and
// between characters.
func TestSized_ACutsPlaceLiesWithinItsOutput(t *testing.T) {
	for _, c := range []struct{ at, want int }{{1, 1}, {4, 4}, {3, 1}, {100, 5}, {-1, 0}} {
		output := "a가b"
		cut := chat.OutputCut{At: c.at, Bytes: 100}
		report := chat.WorkReport{Steps: []chat.Step{{ID: "s", Output: &output, Cut: &cut}}}

		sized := report.Sized()

		require.NotNil(t, sized.Steps[0].Cut)
		assert.Equal(t, chat.OutputCut{At: c.want, Bytes: 100}, *sized.Steps[0].Cut, c.at)
		assert.Equal(t, c.at, cut.At, "the report given is left as it was")
	}
}
