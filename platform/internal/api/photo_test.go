package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// keptPhotos is the photo domain as far as the routes ask it.
type keptPhotos struct {
	photo.Service
	of      map[grn.GRN]string
	uploads [][]byte
	refuses error
	removed []grn.GRN
	// gone has the photo no longer the caller's to read.
	gone bool
}

func (p *keptPhotos) Set(_ context.Context, who grn.GRN, upload []byte) (string, error) {
	if p.refuses != nil {
		return "", p.refuses
	}
	p.uploads = append(p.uploads, upload)
	p.of[who] = "drawn"
	return "drawn", nil
}

func (p *keptPhotos) Remove(_ context.Context, who grn.GRN) error {
	p.removed = append(p.removed, who)
	delete(p.of, who)
	return nil
}

func (p *keptPhotos) Of(context.Context, []grn.GRN) (map[grn.GRN]string, error) {
	return p.of, nil
}

func (p *keptPhotos) May(_ context.Context, _ grn.GRN, id string) error {
	if id != "drawn" || p.gone {
		return photo.ErrNotFound
	}
	return nil
}

func (p *keptPhotos) Read(_ context.Context, _ grn.GRN, id string) ([]byte, error) {
	if id != "drawn" {
		return nil, photo.ErrNotFound
	}
	return []byte("picture"), nil
}

func TestMyPhoto_IsSetCarriedAndRemovedForTheSignedInUser(t *testing.T) {
	f := newFixture(t)
	photos := &keptPhotos{of: map[grn.GRN]string{}}
	f.server.WithPhotos(photos).WithPhotoUploads(true)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")

	set := f.do(t, "PUT", "/me/photo", "bytes", owner)

	require.Equal(t, http.StatusOK, set.Code, set.Body.String())
	assert.Equal(t, "/v1/photos/drawn", *decodeBody[apigen.User](t, set).Photo)
	assert.Equal(t, [][]byte{[]byte("bytes")}, photos.uploads)
	for _, me := range []*apigen.User{
		ptrTo(decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", owner))),
		ptrTo(decodeBody[apigen.User](t, f.do(t, "PATCH", "/me", `{"nickname":"O"}`, owner))),
	} {
		require.NotNil(t, me.Photo)
		assert.Equal(t, "/v1/photos/drawn", *me.Photo)
	}

	me := decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", owner))
	require.NotNil(t, me.PhotoUploads)
	assert.True(t, *me.PhotoUploads)

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/photo", "", owner).Code)

	assert.Equal(t, []grn.GRN{ownerGRN}, photos.removed)
	assert.Nil(t, decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", owner)).Photo)
}

func TestListOrgMembers_CarriesTheirPhotos(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ada := grn.New("root", user.ServiceType, "ada-sub")
	f.sessionCookieFor(t, "ada-sub", "Ada")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(grn.Org(slug), ada, org.RoleMember)))
	f.permit(permission{grn.New("root", user.ServiceType, "owner-sub"), org.ActionOrgMemberList})
	f.server.WithPhotos(&keptPhotos{of: map[grn.GRN]string{ada: "drawn"}}).WithPhotoUploads(true)

	rec := f.do(t, "GET", "/orgs/"+slug+"/members", "", owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	photos := map[string]*string{}
	for _, m := range decodeBody[[]apigen.Member](t, rec) {
		photos[m.UserGrn] = m.Photo
	}
	require.NotNil(t, photos[ada.String()])
	assert.Equal(t, "/v1/photos/drawn", *photos[ada.String()])
	assert.Nil(t, photos["grn:root/iam/user/owner-sub"])
}

func TestGetPhoto_AnswersThePictureAsAJPEGNobodyElsesCacheKeeps(t *testing.T) {
	f := newFixture(t)
	photos := &keptPhotos{}
	f.server.WithPhotos(photos).WithPhotoUploads(true)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	rec := f.do(t, "GET", "/photos/drawn", "", owner)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "picture", rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "private, no-cache", rec.Header().Get("Cache-Control"))
	tag := rec.Header().Get("ETag")
	assert.Equal(t, `"drawn"`, tag)

	ask := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", versioned("/photos/drawn"), nil)
		req.Header.Set("If-None-Match", tag)
		req.AddCookie(owner)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec
	}
	rec = ask()
	assert.Equal(t, http.StatusNotModified, rec.Code)
	assert.Empty(t, rec.Body.String())
	photos.gone = true
	assert.Equal(t, http.StatusNotFound, ask().Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/photos/other", "", owner).Code)
}

func TestPhotoRoutes_Refuse(t *testing.T) {
	f := newFixture(t)
	photos := &keptPhotos{of: map[grn.GRN]string{}}
	f.server.WithPhotos(photos).WithPhotoUploads(true)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	without := newFixture(t)
	without.server.WithPhotoUploads(true)
	other := without.sessionCookieFor(t, "owner-sub", "Owner")

	for _, call := range []struct{ method, path string }{
		{"PUT", "/me/photo"}, {"DELETE", "/me/photo"}, {"GET", "/photos/drawn"},
	} {
		assert.Equal(t, http.StatusUnauthorized, f.do(t, call.method, call.path, "").Code, call.path)
		assert.Equal(t, http.StatusServiceUnavailable,
			without.do(t, call.method, call.path, "", other).Code, call.path)
	}
	long := strings.Repeat("a", photo.MaxUploadBytes+2)
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.do(t, "PUT", "/me/photo", long, owner).Code)
	assert.Empty(t, photos.uploads)
	for err, status := range map[error]int{
		photo.ErrTooLarge:  http.StatusRequestEntityTooLarge,
		photo.ErrType:      http.StatusUnsupportedMediaType,
		photo.ErrNotSquare: http.StatusBadRequest,
	} {
		photos.refuses = err
		assert.Equal(t, status, f.do(t, "PUT", "/me/photo", "x", owner).Code, err.Error())
	}
}

// TestSetMyPhoto_IsRefusedWhereUploadsAreOff: nothing is kept, and a
// photo already set is still removed.
func TestSetMyPhoto_IsRefusedWhereUploadsAreOff(t *testing.T) {
	f := newFixture(t)
	photos := &keptPhotos{of: map[grn.GRN]string{}}
	f.server.WithPhotos(photos)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")

	me := decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", owner))
	require.NotNil(t, me.PhotoUploads)
	assert.False(t, *me.PhotoUploads)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", "/me/photo", "bytes", owner).Code)
	assert.Empty(t, photos.uploads)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/photo", "", owner).Code)
}
