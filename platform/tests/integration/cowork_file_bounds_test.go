package integration_test

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const uploads = "/v1/orgs/acme/cowork/uploads"

// TestCoworkFileBounds_AnOrganizationHoldingItsShareStopsNoOther holds
// every place acme may take, each way, and has another organization
// send a file and take it.
func TestCoworkFileBounds_AnOrganizationHoldingItsShareStopsNoOther(t *testing.T) {
	h := newCoworkHTTP(t)
	acme := h.acme
	for _, way := range []document.Way{document.Sending, document.Receiving} {
		for _, by := range []string{"one", "two"} {
			for range document.MaxPiecesOfCaller {
				release, err := h.store.HoldPiece(way, acme, by, by)
				require.NoError(t, err)
				t.Cleanup(release)
			}
		}
	}
	send := func(who, org string) (string, int, http.Header) {
		base := "/v1/orgs/" + org + "/cowork"
		status, _, u := h.do(who, http.MethodPost, base+"/uploads", map[string]any{"name": "a.txt", "size": 2})
		require.Equal(t, http.StatusCreated, status, u)
		id := u["id"].(string)
		status, head, _ := h.do(who, http.MethodPut, base+"/uploads/"+id+"/parts/0", []byte("hi"))
		return id, status, head
	}
	_, status, head := send("ada", "acme")
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.NotEmpty(t, head.Get("Retry-After"))

	id, status, _ := send("eve", "other")
	require.Equal(t, http.StatusNoContent, status)
	status, _, page := h.do("eve", http.MethodPost, "/v1/orgs/other/cowork/uploads/"+id+"/finish", nil)
	require.Equal(t, http.StatusOK, status, page)
	status, _, _ = h.do("eve", http.MethodGet, "/v1/orgs/other/cowork/nodes/"+page["id"].(string)+"/file", nil)
	assert.Equal(t, http.StatusOK, status)
}

// TestCoworkFileBounds_OnesUnfinishedUploadsReserveAQuarter reserves past
// a quarter of the room with no byte sent.
func TestCoworkFileBounds_OnesUnfinishedUploadsReserveAQuarter(t *testing.T) {
	files := filesIn(memory.New())
	files.FilesLimit = 128 << 20
	w := newUploadWorld(t, "quarter", files)
	ctx := context.Background()
	start := func(by string, size int64) (document.Upload, error) {
		return w.store.StartUpload(ctx, w.org, by, document.UploadDraft{Name: "a", Size: size})
	}
	_, err := start(w.ada, 30<<20)
	require.NoError(t, err)
	_, err = start(w.ada, 3<<20)
	assert.ErrorIs(t, err, document.ErrUploadsRoom)
	_, err = start(w.ada, 2<<20)
	assert.NoError(t, err, "up to the quarter")
	_, err = start(w.sender.String(), 30<<20)
	assert.NoError(t, err, "another's share is their own")

	// One file past the quarter is taken alone.
	big := grn.New(grn.RootOwner, user.ServiceType, "cy").String()
	_, err = start(big, 40<<20)
	require.NoError(t, err)
	_, err = start(big, 1)
	assert.ErrorIs(t, err, document.ErrUploadsRoom)
}

// TestCoworkFileBounds_AWholeFileIsKeptPastOnesOpenUploads puts a file
// in one request while its sender has as many uploads open as one may.
func TestCoworkFileBounds_AWholeFileIsKeptPastOnesOpenUploads(t *testing.T) {
	w := newUploadWorld(t, "oldput", filesIn(memory.New()))
	ctx := context.Background()
	page := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.txt"}, []byte("one"))
	for range document.MaxUploads {
		_, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "b", Size: 1})
		require.NoError(t, err)
	}
	_, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "b", Size: 1})
	require.ErrorIs(t, err, document.ErrUploads)
	_, err = w.store.PutFile(ctx, w.org, w.ada, page.ID, page.Version, []byte("two"))
	assert.NoError(t, err)
}

// TestCoworkFileBounds_AnUploadIsCanceledWithItsPageGone cancels an
// upload whose parent was purged, and has an owner cancel a member's.
func TestCoworkFileBounds_AnUploadIsCanceledWithItsPageGone(t *testing.T) {
	h := newCoworkHTTP(t)
	h.member("cy")
	parent := h.page("Drop", "page")
	start := func(parent any) string {
		t.Helper()
		status, _, out := h.do("bob", http.MethodPost, uploads, map[string]any{"name": "a", "size": 1, "parent": parent})
		require.Equal(t, http.StatusCreated, status, out)
		return out["id"].(string)
	}
	cancel := func(who, id string) int {
		status, _, _ := h.do(who, http.MethodDelete, uploads+"/"+id, nil)
		return status
	}
	under, other := start(parent["id"]), start(nil)
	node := "/v1/orgs/acme/cowork/nodes/" + parent["id"].(string)
	status, _, out := h.do("ada", http.MethodDelete, node, nil)
	require.Less(t, status, 300, out)
	status, _, out = h.do("ada", http.MethodPost, node+"/purge", nil)
	require.Less(t, status, 300, out)
	// bob keeps their membership and loses what let them write.
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	_, err := orgpg.New(p).SetMemberRole(context.Background(), h.acme, bob, org.RoleMember, org.RoleOwner)
	require.NoError(t, err)

	assert.Equal(t, http.StatusNoContent, cancel("bob", under), "who started it, with its parent gone")
	assert.Equal(t, http.StatusNotFound, cancel("cy", other), "another member")
	assert.Equal(t, http.StatusNoContent, cancel("ada", other), "an owner")
	assert.Equal(t, http.StatusNotFound, cancel("ada", other), "gone already")
}

// TestCoworkFileBounds_AFileOfTheSameTypeAndSizeIsTold replaces a file
// with one that differs in its bytes alone, with a screen open on it.
func TestCoworkFileBounds_AFileOfTheSameTypeAndSizeIsTold(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "samefile")
	store := documentpg.New(l.w.pool, l.engine, spaceKeys(t)).WithFiles(filesIn(memory.New()))
	ada := l.w.owner.String()
	page := uploadFile(t, store, l.w.org, ada, document.UploadDraft{Name: "a.txt"}, []byte("one"))
	events, stop := l.feed.Follow(ctx, page.ID)
	defer stop()
	after := uploadFile(t, store, l.w.org, ada, document.UploadDraft{Name: "a.txt", Page: page.ID, Version: page.Version}, []byte("two"))
	require.NotEqual(t, page.File.ID, after.File.ID)
	// The page's making may still be on its way to the stream.
	want := document.PageChange{ID: page.ID, Version: after.Version}
	for told := next(t, events).Page; told == nil || *told != want; told = next(t, events).Page {
	}
}

// member signs in name as a member of acme of no other role.
func (h *coworkHTTP) member(name string) {
	h.t.Helper()
	ctx := context.Background()
	p := connect(h.t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	who := grn.New(grn.RootOwner, user.ServiceType, name)
	require.NoError(h.t, userpg.New(p).Create(ctx, user.New(who, name)))
	require.NoError(h.t, orgpg.New(p).AddMember(ctx, org.NewMembership(h.acme, who, org.RoleMember)))
	token, err := authn.NewToken()
	require.NoError(h.t, err)
	require.NoError(h.t, authnpg.NewSessionStore(p).Create(ctx, token, authn.NewSession(who, time.Hour)))
	h.tokens[name] = token
}
