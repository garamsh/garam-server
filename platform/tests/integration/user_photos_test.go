package integration_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/photo"
	photopg "github.com/garamsh/garam-server/platform/internal/photo/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/cowork"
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
	// The version before goes once it has been empty for a while.
	execSQL(t, w.p, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE version = 1`)
	require.NoError(t, keys.Seal(ctx))
	assert.Zero(t, countRows(t, w.p,
		`SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1 AND version = 1`, w.ada.String()))
	_, err = photos.Read(ctx, w.ada, id)
	assert.NoError(t, err)
}

// stuck is a store that does not delete the object named no.
type stuck struct {
	blob.Store
	no string
}

func (s *stuck) Delete(ctx context.Context, names []string) error {
	var left []string
	rest := slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		if name != s.no {
			return false
		}
		left = append(left, name)
		return true
	})
	if err := s.Store.Delete(ctx, rest); err != nil || len(left) == 0 {
		return err
	}
	return &blob.NotDeletedError{Names: left}
}

// TestUserPhotos_OneThatIsNotDeletedStaysAndHoldsBackNone: a photo whose
// object the store keeps is tried again, and the ones after it, past a
// batch, are cleared meanwhile.
func TestUserPhotos_OneThatIsNotDeletedStaysAndHoldsBackNone(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	store := &stuck{Store: memory.New(), no: "photo-" + strings.Repeat("0", 32)}
	photos := photo.NewService(photopg.New(w.p, photoKeys(t, w.p)), store)
	execSQL(t, w.p, `INSERT INTO user_photos (id) SELECT lpad(to_hex(n), 32, '0') FROM generate_series(0, 150) n`)
	require.NoError(t, store.Put(ctx, store.no, []byte("sealed")))
	require.NoError(t, store.Put(ctx, "photo-"+strings.Repeat("0", 30)+"96", []byte("sealed")))

	require.Error(t, photos.Clear(ctx))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM user_photos`))
	assert.Equal(t, []string{store.no}, objectsOf(t, store))

	freed := store.no
	store.no = ""
	require.NoError(t, photos.Clear(ctx))
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM user_photos`), freed)
	assert.Empty(t, objectsOf(t, store))
}

// TestUserPhotos_AReservationIsClearedOnlyOnceItLapses: an upload being
// stored keeps its object, and one that lapsed loses it and is not taken.
func TestUserPhotos_AReservationIsClearedOnlyOnceItLapses(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	store := memory.New()
	rows := photopg.New(w.p, photoKeys(t, w.p))
	live, lapsed := strings.Repeat("a", 32), strings.Repeat("b", 32)
	require.NoError(t, rows.Reserve(ctx, live, time.Hour))
	require.NoError(t, rows.Reserve(ctx, lapsed, -time.Second))
	for _, id := range []string{live, lapsed} {
		require.NoError(t, store.Put(ctx, "photo-"+id, []byte("sealed")))
	}

	err := rows.Attach(ctx, w.ada, lapsed, photo.Sealing{Key: cowork.NewFileKey(), Size: 1})
	assert.ErrorIs(t, err, photo.ErrBusy)
	require.NoError(t, photo.NewService(rows, store).Clear(ctx))

	assert.Equal(t, []string{"photo-" + live}, objectsOf(t, store))
}

// TestUserPhotos_AreNotReadByASuspendedMember: a membership that is
// suspended reads nobody else's photo.
func TestUserPhotos_AreNotReadByASuspendedMember(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	photos := photo.NewService(photopg.New(w.p, photoKeys(t, w.p)), memory.New())
	id, err := photos.Set(ctx, w.ada, squarePicture(t))
	require.NoError(t, err)

	_, err = w.orgs.SuspendMember(ctx, w.acme, w.bob, org.RoleMember)
	require.NoError(t, err)

	_, err = photos.Read(ctx, w.bob, id)
	assert.ErrorIs(t, err, photo.ErrNotFound)
	assert.ErrorIs(t, photos.May(ctx, w.bob, id), photo.ErrNotFound)
}

// TestUserPhotos_NoRowNamesAreSweptByHand: the sweep of the store finds a
// photo's object that no row names, and no other photo's.
func TestUserPhotos_NoRowNamesAreSweptByHand(t *testing.T) {
	ctx := context.Background()
	w := newErasingWorld(t)
	store := memory.New()
	keys := photoKeys(t, w.p)
	id, err := photo.NewService(photopg.New(w.p, keys), store).Set(ctx, w.ada, squarePicture(t))
	require.NoError(t, err)
	orphan := "photo-" + strings.Repeat("c", 32)
	require.NoError(t, store.Put(ctx, orphan, []byte("sealed")))

	require.NoError(t, keys.WithFiles(documentpg.Files{Store: store}).SweepFiles(ctx,
		time.Now().Add(time.Hour), true, func(blob.Object) error { return nil }))

	assert.Equal(t, []string{"photo-" + id}, objectsOf(t, store))
}
