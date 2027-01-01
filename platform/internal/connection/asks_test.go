package connection

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCutAnswer_KeepsWholeCharactersWithinTheLimit(t *testing.T) {
	whole := strings.Repeat("a", maxAnswer)
	got, cut := cutAnswer(whole)
	assert.Equal(t, whole, got)
	assert.False(t, cut)

	got, cut = cutAnswer(strings.Repeat("a", maxAnswer-1) + "é")
	assert.Equal(t, strings.Repeat("a", maxAnswer-1), got)
	assert.True(t, cut)
}
