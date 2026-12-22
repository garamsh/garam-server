package seal_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam/lib/errorx"
)

var (
	acme  = seal.Owner{GRN: "grn:root/iam/org/acme"}
	other = seal.Owner{GRN: "grn:root/iam/org/other"}
)

func sealer(t *testing.T, fill byte) ca.Sealer {
	t.Helper()
	s, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{fill}, ca.KeySize))
	require.NoError(t, err)
	return s
}

// spaceKey makes a version of owner's key and opens it.
func spaceKey(t *testing.T, k *seal.Keyring, owner seal.Owner, version int32) (seal.SpaceKey, string) {
	t.Helper()
	wrapped, err := k.New(context.Background(), owner, version)
	require.NoError(t, err)
	key, err := k.Open(context.Background(), owner, version, wrapped)
	require.NoError(t, err)
	return key, wrapped
}

func pageOf(t *testing.T, key seal.SpaceKey, id string) *seal.Page {
	t.Helper()
	p, err := key.Page(id)
	require.NoError(t, err)
	return p
}

// TestPage_AValueOpensOnlyWhereItWasSealed seals one value and opens it
// at its place, the control, then under every other page, column, row
// and version of the same key and after a change to each of its bytes.
func TestPage_AValueOpensOnlyWhereItWasSealed(t *testing.T) {
	keys := seal.NewKeyring(seal.NewFileRoot(sealer(t, 7)))
	key, _ := spaceKey(t, keys, acme, 1)
	next, _ := spaceKey(t, keys, acme, 2)
	at := seal.Place{Column: "nodes.title", Row: "3"}
	page := pageOf(t, key, "p1")
	sealed, err := page.Seal(at, []byte("Plans"))
	require.NoError(t, err)
	assert.Len(t, sealed, len("Plans")+seal.Overhead)
	assert.NotContains(t, string(sealed), "Plans")
	opened, err := page.Open(at, sealed)
	require.NoError(t, err)
	assert.Equal(t, "Plans", string(opened))
	again, err := page.Seal(at, []byte("Plans"))
	require.NoError(t, err)
	assert.NotEqual(t, sealed, again, "one text sealed twice does not show as one")

	for name, open := range map[string]func() ([]byte, error){
		"another page":    func() ([]byte, error) { return pageOf(t, key, "p2").Open(at, sealed) },
		"another column":  func() ([]byte, error) { return page.Open(seal.Place{Column: "nodes.body", Row: "3"}, sealed) },
		"another row":     func() ([]byte, error) { return page.Open(seal.Place{Column: "nodes.title", Row: "4"}, sealed) },
		"a shifted split": func() ([]byte, error) { return page.Open(seal.Place{Column: "nodes.title3"}, sealed) },
		"another version": func() ([]byte, error) { return pageOf(t, next, "p1").Open(at, sealed) },
		"nothing":         func() ([]byte, error) { return page.Open(at, nil) },
	} {
		_, err := open()
		assert.ErrorIs(t, err, seal.ErrSealed, name)
	}
	for i := range sealed {
		changed := bytes.Clone(sealed)
		changed[i] ^= 1
		_, err := page.Open(at, changed)
		assert.ErrorIs(t, err, seal.ErrSealed, "byte %d", i)
	}

	empty, err := page.Seal(at, nil)
	require.NoError(t, err)
	opened, err = page.Open(at, empty)
	require.NoError(t, err)
	assert.NotNil(t, opened, "what holds nothing is not NULL")
	assert.Empty(t, opened)
}

// TestKeyring_AWrappedKeyOpensOnlyAsWhatItsRowNames holds that a
// wrapped key copied to another owner or version, or under another root
// key, does not open, whether or not the process opened it before.
func TestKeyring_AWrappedKeyOpensOnlyAsWhatItsRowNames(t *testing.T) {
	ctx := context.Background()
	warm := seal.NewKeyring(seal.NewFileRoot(sealer(t, 7)))
	_, wrapped := spaceKey(t, warm, acme, 1)
	cold := seal.NewKeyring(seal.NewFileRoot(sealer(t, 7)))
	for name, k := range map[string]*seal.Keyring{"opened before": warm, "never opened": cold} {
		_, err := k.Open(ctx, other, 1, wrapped)
		assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%s, another owner: %v", name, err)
		_, err = k.Open(ctx, acme, 2, wrapped)
		assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%s, another version: %v", name, err)
		_, err = k.Open(ctx, acme, 1, wrapped)
		assert.NoError(t, err, "%s, its own row", name)
	}
	_, err := seal.NewKeyring(seal.NewFileRoot(sealer(t, 8))).Open(ctx, acme, 1, wrapped)
	assert.Error(t, err, "another root key")
	_, err = cold.Open(ctx, acme, 1, "vault:v1:AAAA")
	assert.Error(t, err, "a key Transit wrapped")

	rewrapped, err := warm.Rewrap(ctx, wrapped)
	require.NoError(t, err)
	assert.NotEqual(t, wrapped, rewrapped)
	key, err := cold.Open(ctx, acme, 1, wrapped)
	require.NoError(t, err)
	same, err := cold.Open(ctx, acme, 1, rewrapped)
	require.NoError(t, err)
	at := seal.Place{Column: "c"}
	sealed, err := pageOf(t, key, "p").Seal(at, []byte("x"))
	require.NoError(t, err)
	_, err = pageOf(t, same, "p").Open(at, sealed)
	assert.NoError(t, err, "it is the same key, wrapped anew")
}

// TestSpaceKey_PrintsNoKey prints a key in every way fmt has.
func TestSpaceKey_PrintsNoKey(t *testing.T) {
	key, _ := spaceKey(t, seal.NewKeyring(seal.NewFileRoot(sealer(t, 7))), acme, 3)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%d", "%q"} {
		assert.Equal(t, "space key version 3", fmt.Sprintf(verb, key), verb)
	}
}
