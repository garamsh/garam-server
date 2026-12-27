package integration_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/photo"
	photopg "github.com/garamsh/garam-server/platform/internal/photo/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// photosMigration is the one that adds the table of the photos.
const photosMigration = 250

func squarePicture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	return b.Bytes()
}

// photoKeys are the space keys a photo's own key is sealed under.
func photoKeys(t *testing.T, p *pgxpool.Pool) *documentpg.Store {
	t.Helper()
	return documentpg.New(p, yjsEngine(t), spaceKeys(t))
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
	photos := photo.NewService(photopg.New(w.p, photoKeys(t, w.p)), memory.New())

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
	photos := photo.NewService(photopg.New(w.p, photoKeys(t, w.p)), store)
	set := func(who grn.GRN) string {
		id, err := photos.Set(ctx, who, squarePicture(t))
		require.NoError(t, err)
		return id
	}
	// Nothing here sweeps: a change and a removal delete at once.
	kept := func() []string { return objectsOf(t, store) }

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
	require.NoError(t, photos.Clear(ctx))
	assert.Empty(t, kept())
}

// bytesAt is what the store holds under name.
func bytesAt(t *testing.T, store blob.Store, name string) []byte {
	t.Helper()
	b, err := store.Get(context.Background(), name)
	require.NoError(t, err)
	return b
}

// TestUserPhotos_AreSealedInTheStoreAndOpenAtTheirOwnPlaceAlone: what the
// store holds is no picture, and one put at another photo's address does
// not open there.
func TestUserPhotos_AreSealedInTheStoreAndOpenAtTheirOwnPlaceAlone(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	store := memory.New()
	photos := photo.NewService(photopg.New(w.p, photoKeys(t, w.p)), store)
	mine, err := photos.Set(ctx, w.ada, squarePicture(t))
	require.NoError(t, err)
	theirs, err := photos.Set(ctx, w.bob, squarePicture(t))
	require.NoError(t, err)

	drawn, err := photos.Read(ctx, w.ada, mine)
	require.NoError(t, err)
	held := bytesAt(t, store, "photo-"+mine)
	_, _, err = image.Decode(bytes.NewReader(held))
	assert.ErrorIs(t, err, image.ErrFormat)
	assert.NotContains(t, string(held), string(drawn[:32]))

	require.NoError(t, store.Put(ctx, "photo-"+mine, bytesAt(t, store, "photo-"+theirs)))
	_, err = photos.Read(ctx, w.ada, mine)
	assert.Error(t, err)
}

// TestUserPhotos_StayReadableAfterTheirKeyIsRotated: a rotation of the
// person's space key seals the photo's key again and the version before
// it can go.
func TestUserPhotos_StayReadableAfterTheirKeyIsRotated(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	keys := photoKeys(t, w.p)
	photos := photo.NewService(photopg.New(w.p, keys), memory.New())
	id, err := photos.Set(ctx, w.ada, squarePicture(t))
	require.NoError(t, err)

	all, err := keys.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range all {
		if k.Owner == w.ada.String() {
			_, err := keys.Rotate(ctx, k)
			require.NoError(t, err)
		}
	}
	require.NoError(t, keys.Seal(ctx))

	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM user_photos WHERE id = $1 AND key_version = 2`, id))
	_, err = photos.Read(ctx, w.ada, id)
	assert.NoError(t, err)
}
