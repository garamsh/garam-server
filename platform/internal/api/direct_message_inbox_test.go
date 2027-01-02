package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFirstSentence_EndsAtAMarkOrALine(t *testing.T) {
	for words, want := range map[string]string{
		"Count 1.5 boxes. Then go": "Count 1.5 boxes.",
		"Now? Later":               "Now?",
		"다 됐습니다。다음":                "다 됐습니다。",
		"no mark\nnext":            "no mark",
		"ends here.":               "ends here.",
	} {
		assert.Equal(t, want, firstSentence(words), words)
	}
}
