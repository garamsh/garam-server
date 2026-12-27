package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// photoCache has a browser ask before it shows a photo it kept, so that
// one removed or no longer the reader's is not shown.
const photoCache = "private, no-cache"

// WithPhotos sets what keeps people's photos (ADR-0457). Without it
// nobody has one and its routes answer unavailable.
func (s *Server) WithPhotos(photos photo.Service) *Server {
	s.photos = photos
	return s
}

// WithPhotoUploads says whether a new photo is taken. A photo already
// set is read and deleted either way.
func (s *Server) WithPhotoUploads(on bool) *Server {
	s.photoUploads = on
	return s
}

var errPhotoUploadsOff = errorx.New(errorx.KindPermissionDenied, "this deployment takes no new photo")

// SetMyPhoto makes the body the photo of the signed-in user.
func (s *Server) SetMyPhoto(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if !s.photoUploads {
		writeError(w, errPhotoUploadsOff)
		return
	}
	if s.photos == nil {
		writeError(w, photo.ErrUnavailable)
		return
	}
	upload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, photo.MaxUploadBytes+1))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, photo.ErrTooLarge)
			return
		}
		writeError(w, errorx.Wrap(err, "request body", errorx.KindInvalidArgument))
		return
	}
	id, err := s.photos.Set(r.Context(), u.GRN, upload)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.User{Grn: u.GRN.String(), Nickname: u.Nickname, Photo: photoPath(id)})
}

// DeleteMyPhoto leaves the signed-in user without a photo.
func (s *Server) DeleteMyPhoto(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.photos == nil {
		writeError(w, photo.ErrUnavailable)
		return
	}
	if err := s.photos.Remove(r.Context(), u.GRN); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetPhoto answers a photo to who may read it.
func (s *Server) GetPhoto(w http.ResponseWriter, r *http.Request, id string) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.photos == nil {
		writeError(w, photo.ErrUnavailable)
		return
	}
	h := w.Header()
	tag := `"` + id + `"`
	if namesTag(r.Header.Get("If-None-Match"), tag) {
		if err := s.photos.May(r.Context(), u.GRN, id); err != nil {
			writeError(w, err)
			return
		}
		h.Set("Cache-Control", photoCache)
		h.Set("ETag", tag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	picture, err := s.photos.Read(r.Context(), u.GRN, id)
	if err != nil {
		writeError(w, err)
		return
	}
	h.Set("ETag", tag)
	h.Set("Content-Type", photo.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", photoCache)
	_, _ = w.Write(picture)
}

// namesTag is whether an If-None-Match of list names tag.
func namesTag(list, tag string) bool {
	for _, one := range strings.Split(list, ",") {
		if strings.TrimPrefix(strings.TrimSpace(one), "W/") == tag {
			return true
		}
	}
	return false
}

// photoPath is the path a photo is read at, nil for no photo.
func photoPath(id string) *string {
	if id == "" {
		return nil
	}
	path := "/v1/photos/" + id
	return &path
}

// photoOf is the path of the photo of who, nil where they have none.
func (s *Server) photoOf(ctx context.Context, who grn.GRN) (*string, error) {
	ids, err := s.photoIDs(ctx, []grn.GRN{who})
	if err != nil {
		return nil, err
	}
	return photoPath(ids[who]), nil
}

func (s *Server) photoIDs(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error) {
	if s.photos == nil {
		return nil, nil
	}
	return s.photos.Of(ctx, users)
}

// membersToAPI renders memberships with their members' names and photos.
func (s *Server) membersToAPI(ctx context.Context, members []*org.Membership) ([]apigen.Member, error) {
	nicknames, err := s.nicknamesOf(ctx, members)
	if err != nil {
		return nil, err
	}
	users := make([]grn.GRN, len(members))
	for i, m := range members {
		users[i] = m.User
	}
	photos, err := s.photoIDs(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.Member, len(members))
	for i, m := range members {
		out[i] = memberToAPI(m, nicknames[m.User.String()])
		out[i].Photo = photoPath(photos[m.User])
	}
	return out, nil
}
