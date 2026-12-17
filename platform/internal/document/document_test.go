package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/errorx"
)

func ptr[T any](v T) *T { return &v }

// noOld answers no earlier version, for a change written over the latest.
func noOld(int) (string, error) { return "", document.ErrVersion }

const canvas = "garam-canvas 1\n# {\"id\":\"p1\",\"name\":\"Plan\"}\n" +
	"{\"id\":\"a\",\"type\":\"rectangle\",\"x\":1,\"y\":2,\"width\":3,\"height\":4}\n"

func TestContent_ACanvasReadsAsPagesOfElements(t *testing.T) {
	assert.NoError(t, document.Content(document.FormatCanvas, canvas))
	for name, content := range map[string]string{
		"no signature":  "# {\"id\":\"p\",\"name\":\"x\"}\n",
		"no page":       "garam-canvas 1\n",
		"element first": "garam-canvas 1\n{\"id\":\"a\",\"type\":\"rectangle\"}\n",
		"unknown type":  "garam-canvas 1\n# {\"id\":\"p\",\"name\":\"x\"}\n{\"id\":\"a\",\"type\":\"cube\"}\n",
		"twice":         canvas + "{\"id\":\"a\",\"type\":\"ellipse\"}\n",
	} {
		err := document.Content(document.FormatCanvas, content)
		require.Error(t, err, name)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name)
	}
	assert.NoError(t, document.Content(document.FormatMarkdown, "garam-canvas 0"), "only a canvas is read as one")
}

func TestContent_RefusesWhatTheHubRefuses(t *testing.T) {
	assert.ErrorIs(t, document.Content(document.FormatMarkdown, "\x1b[31m"), document.ErrEncoding)
	assert.ErrorIs(t, document.Content(document.FormatMarkdown, string(make([]byte, document.MaxContentBytes+1))), document.ErrEncoding)
	big := make([]byte, document.MaxContentBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	assert.ErrorIs(t, document.Content(document.FormatMarkdown, string(big)), document.ErrTooLarge)
}

func TestMerge_AChangeOverAnEarlierVersionKeepsWhatOthersWrote(t *testing.T) {
	merged, err := document.Merge("one\ntwo\nthree\n", "one\ntwo\nTHREE\n", "ONE\ntwo\nthree\n")
	require.NoError(t, err)
	assert.Equal(t, "ONE\ntwo\nTHREE\n", merged, "both editors keep their work")
}

func TestMerge_AChangeWhereOthersChangedTheSamePlaceConflicts(t *testing.T) {
	_, err := document.Merge("one\n", "uno\n", "ONE\n")
	assert.ErrorIs(t, err, document.ErrConflict)
}
