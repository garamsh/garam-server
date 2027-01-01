package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A channel is told of a call only where nothing else in it could be read
// as its channel.
func TestChannelArgument_IsTheOneOfThatName(t *testing.T) {
	for arguments, want := range map[string]string{
		`{"text":"hi","channel":"a"}`:   "a",
		`{"text":"hi"}`:                 "",
		`{"channel":"a","Channel":"b"}`: "",
		`{"Channel":"a","channel":"b"}`: "",
		`{"channel":"a","channel":"b"}`: "",
		`{"CHANNEL":"a","text":"hi"}`:   "",
	} {
		read, err := callArguments(arguments)
		require.NoError(t, err)
		got := channelArgument(read)
		if want == "" {
			assert.Nil(t, got, arguments)
			continue
		}
		require.NotNil(t, got, arguments)
		assert.Equal(t, want, got.Text)
	}
}
