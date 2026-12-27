package integration_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/photo"
	photopg "github.com/garamsh/garam-server/platform/internal/photo/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func squarePicture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	return b.Bytes()
}

func objectsOf(t *testing.T, store blob.Store) []string {
	t.Helper()
	var names []string
	for o, err := range store.List(context.Background()) {
		require.NoError(t, err)
		names = append(names, o.Name)
	}
	return names
}

// TestUserPhotos_AreReadByTheirPersonAndThoseOfTheirOrganizations: a photo
// is read by its person and by an active member of an organization they
// are in, and by nobody else.
func TestUserPhotos_AreReadByTheirPersonAndThoseOfTheirOrganizations(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	stranger := grnOf("user", "sol")
	require.NoError(t, userpg.New(w.p).Create(ctx, user.New(stranger, "Sol")))
	photos := photo.NewService(photopg.New(w.p), memory.New())

	id, err := photos.Set(ctx, w.ada, squarePicture(t))
	require.NoError(t, err)

	for name, reader := range map[string]grn.GRN{"their person": w.ada, "a member": w.bob, "the owner": w.ina} {
		_, err := photos.Read(ctx, reader, id)
		assert.NoError(t, err, name)
	}
	_, err = photos.Read(ctx, stranger, id)
	assert.ErrorIs(t, err, photo.ErrNotFound)
	_, err = photos.Read(ctx, w.ada, "00000000000000000000000000000000")
	assert.ErrorIs(t, err, photo.ErrNotFound)

	require.NoError(t, w.orgs.RemoveMember(ctx, w.acme, w.bob, ""))
	_, err = photos.Read(ctx, w.bob, id)
	assert.ErrorIs(t, err, photo.ErrNotFound, "one removed from the organization")
}

// TestUserPhotos_GoWithAChangeARemovalAndTheAccount: the object of a photo
// that was replaced, removed or whose account was erased is deleted.
func TestUserPhotos_GoWithAChangeARemovalAndTheAccount(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	store := memory.New()
	photos := photo.NewService(photopg.New(w.p), store)
	set := func(who grn.GRN) string {
		id, err := photos.Set(ctx, who, squarePicture(t))
		require.NoError(t, err)
		return id
	}
	kept := func() []string {
		require.NoError(t, photos.Clear(ctx))
		return objectsOf(t, store)
	}

	first := set(w.ada)
	second := set(w.ada)
	assert.NotEqual(t, first, second)
	assert.Equal(t, []string{"photo-" + second}, kept())
	_, err := photos.Read(ctx, w.ada, first)
	assert.ErrorIs(t, err, photo.ErrNotFound)

	require.NoError(t, photos.Remove(ctx, w.ada))
	assert.Empty(t, kept())

	set(w.bob)
	w.ask(t, w.bob)
	require.NoError(t, w.accounts.Erase(ctx, w.bob))
	assert.Empty(t, kept())
}
