package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TestHolder_ACallerAndAnOrganizationHoldAShare fills the places one
// caller and then one organization may take.
func TestHolder_ACallerAndAnOrganizationHoldAShare(t *testing.T) {
	h := document.NewHolder(document.MaxPiecesHeld)
	acme, other := grn.New(grn.RootOwner, "org", "acme"), grn.New(grn.RootOwner, "org", "other")
	hold := func(org grn.GRN, by string, way document.Way) func() {
		t.Helper()
		release, err := h.Hold(way, org, by)
		require.NoError(t, err)
		return release
	}
	refused := func(org grn.GRN, by string, way document.Way) {
		t.Helper()
		_, err := h.Hold(way, org, by)
		require.ErrorIs(t, err, document.ErrPiecesShare)
		assert.True(t, errorx.IsKind(err, errorx.KindResourceExhausted))
		var retry *document.RetryError
		require.ErrorAs(t, err, &retry)
		assert.Positive(t, retry.After)
	}
	var first func()
	for range 4 {
		first = hold(acme, "ada", document.Receiving)
	}
	refused(acme, "ada", document.Receiving)
	for range 4 {
		hold(acme, "bob", document.Receiving)
	}
	refused(acme, "cy", document.Receiving)
	hold(acme, "ada", document.Sending)
	for range 4 {
		hold(other, "eve", document.Receiving)
	}
	first()
	hold(acme, "cy", document.Receiving)

	// Another two organizations and the process is full, which is no
	// caller's share.
	for range 4 {
		hold(other, "fay", document.Receiving)
	}
	_, err := h.Hold(document.Receiving, grn.New(grn.RootOwner, "org", "third"), "gil")
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
}
