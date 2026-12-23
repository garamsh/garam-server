package user_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

func TestParseNickname_TrimsAndBounds(t *testing.T) {
	got, err := user.ParseNickname("  가람 Ada  ")
	require.NoError(t, err)
	assert.Equal(t, "가람 Ada", got)

	long := strings.Repeat("가", user.NicknameMaxLength)
	got, err = user.ParseNickname(long)
	require.NoError(t, err)
	assert.Equal(t, long, got, "the bound counts characters, not bytes")

	for name, in := range map[string]string{
		"empty":    "",
		"blank":    " \t ",
		"too long": long + "가",
		"NUL":      "a\x00b",
		"not UTF8": "a\xffb",
		"unseen":   "a\u202eb",
	} {
		_, err := user.ParseNickname(in)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name)
	}
}
