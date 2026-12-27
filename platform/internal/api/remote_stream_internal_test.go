package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
)

// The limits are over more devices than a test adds to a list.
func TestOpenStreams_AreBoundedForAnAccountAndAProcess(t *testing.T) {
	open := openStreams{of: map[grn.GRN]int{}}
	ada, bob := grn.New(grn.RootOwner, "user", "ada"), grn.New(grn.RootOwner, "user", "bob")
	var release func()
	for range StreamsOfAnAccount {
		var ok bool
		release, ok = open.hold(ada)
		require.True(t, ok)
	}
	_, ok := open.hold(ada)
	assert.False(t, ok, "one account's")
	_, ok = open.hold(bob)
	assert.True(t, ok, "another's")
	release()
	_, ok = open.hold(ada)
	assert.True(t, ok, "given back")

	open.all = streamsOfAProcess
	_, ok = open.hold(grn.New(grn.RootOwner, "user", "eve"))
	assert.False(t, ok, "the process's")
}
