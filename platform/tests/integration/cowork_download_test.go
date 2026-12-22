package integration_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
)

// got is what a download answered. Err is set where its body ended
// short of what its headers named.
type got struct {
	status int
	header http.Header
	body   []byte
	err    error
}

// download takes the file of the page id as who, with headers.
func (h *coworkHTTP) download(who, id, query string, headers map[string]string) got {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.server.URL+"/v1/orgs/acme/cowork/nodes/"+id+"/file"+query, nil)
	require.NoError(h.t, err)
	req.Header.Set("Authorization", "Bearer "+h.tokens[who])
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(h.t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return got{res.StatusCode, res.Header, body, err}
}

// filed is a coworkHTTP over a store of objects whose reads are counted,
// with a file of data in it.
func filed(t *testing.T, under blob.Store, name string, data []byte) (*coworkHTTP, *watchedStore, document.Node) {
	t.Helper()
	h := newCoworkHTTP(t)
	held := &watchedStore{Store: under}
	h.store.WithFiles(filesIn(held))
	n := uploadFile(t, h.store, h.acme, h.user("ada"), document.UploadDraft{Name: name}, data)
	return h, held, n
}

func (h *coworkHTTP) user(name string) string { return "grn:root/iam/user/" + name }

// TestCoworkFile_ARangeReadsThePiecesItTouches takes ranges of a file of
// three pieces from the store of the stack.
func TestCoworkFile_ARangeReadsThePiecesItTouches(t *testing.T) {
	data := randomBytes(2*pieceSize + 9)
	h, held, n := filed(t, newFileStore(t), "a.bin", data)
	size := strconv.Itoa(len(data))
	read := func(ranged string, from, to, gets int) got {
		t.Helper()
		before := held.gets.Load()
		g := h.download("bob", n.ID, "", map[string]string{"Range": ranged})
		require.NoError(t, g.err, ranged)
		require.Equal(t, http.StatusPartialContent, g.status, ranged)
		assert.Equal(t, "bytes "+strconv.Itoa(from)+"-"+strconv.Itoa(to)+"/"+size, g.header.Get("Content-Range"), ranged)
		assert.True(t, string(data[from:to+1]) == string(g.body), "%s: the bytes of the range", ranged)
		assert.EqualValues(t, gets, held.gets.Load()-before, "%s: reads of the store", ranged)
		return g
	}
	last := read("bytes=-1", len(data)-1, len(data)-1, 1)
	read("bytes=-9", len(data)-9, len(data)-1, 0)
	read("bytes="+strconv.Itoa(pieceSize-1)+"-"+strconv.Itoa(pieceSize), pieceSize-1, pieceSize, 2)

	whole := h.download("bob", n.ID, "", nil)
	require.Equal(t, http.StatusOK, whole.status)
	assert.True(t, string(data) == string(whole.body))
	assert.Equal(t, "bytes", whole.header.Get("Accept-Ranges"))
	tag := whole.header.Get("ETag")
	assert.Equal(t, `"`+n.File.ID+`"`, tag)
	assert.Equal(t, last.header.Get("ETag"), tag)

	several := h.download("bob", n.ID, "", map[string]string{"Range": "bytes=0-1,4-5"})
	assert.Equal(t, http.StatusOK, several.status, "several ranges are the whole")
	assert.Len(t, several.body, len(data))
	stale := h.download("bob", n.ID, "", map[string]string{"Range": "bytes=0-0", "If-Range": `"another"`})
	assert.Equal(t, http.StatusOK, stale.status, "a range of another file is the whole of this one")
	same := h.download("bob", n.ID, "", map[string]string{"Range": "bytes=0-0", "If-Range": tag})
	assert.Equal(t, http.StatusPartialContent, same.status)

	past := h.download("bob", n.ID, "", map[string]string{"Range": "bytes=" + size + "-"})
	assert.Equal(t, http.StatusRequestedRangeNotSatisfiable, past.status)
	assert.Equal(t, "bytes */"+size, past.header.Get("Content-Range"))
	for _, g := range []got{whole, same, past, h.download("eve", n.ID, "", nil)} {
		assert.Equal(t, "nosniff", g.header.Get("X-Content-Type-Options"), g.status)
		assert.Equal(t, "default-src 'none'; sandbox", g.header.Get("Content-Security-Policy"), g.status)
		assert.Equal(t, "private, no-store", g.header.Get("Cache-Control"), g.status)
	}
	assert.Equal(t, `attachment; filename=a.bin`, whole.header.Get("Content-Disposition"))
	assert.Equal(t, http.StatusForbidden, h.download("eve", n.ID, "", map[string]string{"Range": "bytes=0-0"}).status,
		"who asks is decided for a range too")
}

// TestCoworkFile_APieceOutOfItsPlaceEndsTheAnswerShort puts one object
// where another was: the second piece of the file, and then a piece of
// another file.
func TestCoworkFile_APieceOutOfItsPlaceEndsTheAnswerShort(t *testing.T) {
	ctx := context.Background()
	data := randomBytes(3 * pieceSize)
	logged := &lockedBuffer{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	for name, take := range map[string]string{
		"a later piece of the same file": `SELECT object_id::text FROM cowork_blob_pieces WHERE number = 2 AND blob_id = $1`,
		"the same piece of another file": `SELECT object_id::text FROM cowork_blob_pieces WHERE number = 1 AND blob_id <> $1`,
	} {
		under := memory.New()
		h, _, n := filed(t, under, "a.bin", data)
		uploadFile(t, h.store, h.acme, h.user("ada"), document.UploadDraft{Name: "b.bin"}, data)
		p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
		var second, other string
		require.NoError(t, p.QueryRow(ctx, `SELECT object_id::text FROM cowork_blob_pieces WHERE number = 1 AND blob_id = $1`, n.File.ID).Scan(&second))
		require.NoError(t, p.QueryRow(ctx, take, n.File.ID).Scan(&other))
		sealed, err := under.Get(ctx, other)
		require.NoError(t, err)
		require.NoError(t, under.Put(ctx, second, sealed))
		for _, ranged := range []string{"", "bytes=1-"} {
			g := h.download("ada", n.ID, "", map[string]string{"Range": ranged})
			assert.Contains(t, []int{http.StatusOK, http.StatusPartialContent}, g.status, "%s %s", name, ranged)
			assert.ErrorIs(t, g.err, io.ErrUnexpectedEOF, "%s %s: the reader is told it is not the whole", name, ranged)
			assert.Less(t, len(g.body), 2*pieceSize, "%s %s: nothing past the piece", name, ranged)
		}
		first := h.download("ada", n.ID, "", map[string]string{"Range": "bytes=" + strconv.Itoa(pieceSize) + "-"})
		assert.GreaterOrEqual(t, first.status, http.StatusInternalServerError, "%s: a range that starts there is refused", name)
		assert.Contains(t, logged.String(), "file="+n.File.ID, name)
		assert.NotContains(t, logged.String(), "a.bin", "%s: the log does not name the file", name)
	}
}

// TestCoworkFile_AVersionNamesItsFileAndARevertTakesItBack replaces a
// file with one of the same type and size, and goes back.
func TestCoworkFile_AVersionNamesItsFileAndARevertTakesItBack(t *testing.T) {
	h, _, one := filed(t, memory.New(), "a.txt", []byte("one"))
	two := uploadFile(t, h.store, h.acme, h.user("ada"), document.UploadDraft{Name: "a.txt", Page: one.ID, Version: one.Version}, []byte("two"))
	old := h.download("ada", one.ID, "?version="+strconv.Itoa(one.Version), nil)
	require.Equal(t, http.StatusOK, old.status)
	assert.Equal(t, "one", string(old.body))
	assert.Equal(t, "two", string(h.download("ada", one.ID, "", nil).body))
	assert.GreaterOrEqual(t, h.download("ada", one.ID, "?version=99", nil).status, http.StatusBadRequest)

	revert := func(to int) {
		t.Helper()
		status, _, out := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages/"+one.ID+"/revert", map[string]any{"version": to})
		require.Equal(t, http.StatusOK, status, out)
	}
	revert(one.Version)
	back := h.download("ada", one.ID, "", nil)
	assert.Equal(t, "one", string(back.body))
	assert.Equal(t, `"`+one.File.ID+`"`, back.header.Get("ETag"))
	revert(two.Version)
	assert.Equal(t, "two", string(h.download("ada", one.ID, "", nil).body))

	// A version kept before versions named their files records none.
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	execSQL(t, p, `UPDATE cowork_node_versions SET file_id = NULL WHERE node_id = $1 AND version = $2`, one.ID, one.Version)
	deletions := countRows(t, p, `SELECT count(*) FROM cowork_object_deletions`)
	revert(one.Version)
	assert.Equal(t, "two", string(h.download("ada", one.ID, "", nil).body), "the file of now stays")
	assert.Equal(t, deletions, countRows(t, p, `SELECT count(*) FROM cowork_object_deletions`), "and is not to be deleted")
}

// TestCoworkFile_WhatIsDeletedIsReadNoMoreAndGivesItsRoomBack counts a
// file replaced and then purged.
func TestCoworkFile_WhatIsDeletedIsReadNoMoreAndGivesItsRoomBack(t *testing.T) {
	ctx := context.Background()
	h, _, one := filed(t, memory.New(), "a.txt", []byte("one"))
	ada := h.user("ada")
	uploadFile(t, h.store, h.acme, ada, document.UploadDraft{Name: "a.txt", Page: one.ID, Version: one.Version}, []byte("three"))
	usage := func() (int64, int64) {
		u, err := h.store.FilesUsage(ctx, h.acme)
		require.NoError(t, err)
		return u.Used, u.Returning
	}
	used, returning := usage()
	assert.Equal(t, []int64{8, 0}, []int64{used, returning}, "a version keeps its file")
	require.Equal(t, http.StatusPartialContent, h.download("ada", one.ID, "", map[string]string{"Range": "bytes=0-0"}).status)
	_, err := h.store.TrashNode(ctx, h.acme, ada, one.ID, nil)
	require.NoError(t, err)
	used, returning = usage()
	assert.Equal(t, []int64{8, 0}, []int64{used, returning}, "so does the trash")
	require.NoError(t, h.store.PurgeNode(ctx, h.acme, ada, one.ID, true, nil))
	assert.Equal(t, http.StatusNotFound, h.download("ada", one.ID, "", map[string]string{"Range": "bytes=0-0"}).status,
		"a piece held in memory is not answered")
	used, returning = usage()
	assert.Equal(t, []int64{0, 8}, []int64{used, returning}, "the room comes back with the objects")
}

// TestCoworkFile_APublicLinkAndAnExportRefuseAFile asks for both ways a
// page leaves the organization.
func TestCoworkFile_APublicLinkAndAnExportRefuseAFile(t *testing.T) {
	h, _, n := filed(t, memory.New(), "a.txt", []byte("bytes-nobody-outside-reads"))
	at := "/v1/orgs/acme/cowork/nodes/" + n.ID
	for _, call := range [][2]string{{http.MethodPut, at + "/publication"}, {http.MethodGet, at + "/export"}} {
		status, _, out := h.do("ada", call[0], call[1], nil)
		assert.Equal(t, http.StatusBadRequest, status, call)
		assert.NotContains(t, fmt.Sprint(out), "bytes-nobody-outside-reads", call)
	}
}

// TestCoworkFile_ASweepTakesWhatNoRowNames lists, and then deletes, an
// object of the store of the stack that nothing names.
func TestCoworkFile_ASweepTakesWhatNoRowNames(t *testing.T) {
	ctx := context.Background()
	under := newFileStore(t)
	h, _, _ := filed(t, under, "a.txt", []byte("one"))
	stray := "7b0c1c3e-4a0e-4c1c-9d2a-2f0a3b1d5e11"
	require.NoError(t, under.Put(ctx, stray, []byte("x")))
	// Neither is a name this server gives: the second is an ID written
	// another way.
	others := []string{"-backup/" + stray, strings.ToUpper(stray)}
	for _, other := range others {
		require.NoError(t, under.Put(ctx, other, []byte("x")))
	}
	sweep := func(before time.Time, remove bool) []string {
		t.Helper()
		var found []string
		require.NoError(t, h.store.SweepFiles(ctx, before, remove, func(o blob.Object) error {
			found = append(found, o.Name)
			return nil
		}))
		return found
	}
	later := time.Now().Add(time.Hour)
	assert.Empty(t, sweep(time.Now().Add(-time.Hour), true), "a younger one is left")
	assert.Equal(t, []string{stray}, sweep(later, false))
	assert.Len(t, objects(t, under), 4, "listing deletes nothing")
	assert.Equal(t, []string{stray}, sweep(later, true))
	left := objects(t, under)
	assert.Len(t, left, 3)
	assert.NotContains(t, left, stray)
	assert.Subset(t, left, others)
}

// TestCoworkFile_APrefixHoldsNoObjectOfAnother lists the store of the
// stack under a prefix that another one starts with.
func TestCoworkFile_APrefixHoldsNoObjectOfAnother(t *testing.T) {
	ctx := context.Background()
	prefix := "upload/" + rand.Text() + "/"
	base, err := fileStoreAt(prefix)
	require.NoError(t, err)
	t.Cleanup(func() { _ = base.Delete(context.Background(), objects(t, base)) })
	require.NoError(t, base.Put(ctx, "p-backup/a", []byte("x")))
	require.NoError(t, base.Put(ctx, "p/b", []byte("x")))
	under, err := fileStoreAt(prefix + "p")
	require.NoError(t, err)
	assert.Equal(t, []string{"b"}, objects(t, under))
}
