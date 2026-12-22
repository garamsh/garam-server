package api

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

// A file is sent in parts (ADR-0385, garam's ADR-0387). Whether the
// caller may still write where it goes is asked at every call.

// pieceTime is how long a part has to arrive, and a piece to be taken:
// 4 MiB at 70 kB a second, past what the listener gives a request.
const pieceTime = time.Minute

var (
	errViewUnconfigured = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.view_unconfigured",
		"this garam has no host to show a file from", nil)
	errOlderFile = errorx.New(errorx.KindUnimplemented, "only the file of a page's latest version is served")
)

// uploader is who sends a file, a registered bot too. A delegated
// token's scope is asked before the draft or the upload is read, which
// say where to ask the rest.
func (s *Server) uploader(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	c, err := s.coworkMaker(r, orgSlug)
	if err != nil || c.user.OnBehalfOf.IsZero() {
		return c, err
	}
	return c, identity.RequireScope(c.user.Scope, org.ActionDocumentWrite)
}

// uploadCall answers an upload of the caller's own, who may still write
// where it goes: on the page whose file it is, or where its new page
// goes.
func (s *Server) uploadCall(r *http.Request, orgSlug apigen.Org, id apigen.CoworkUploadID) (*caller, document.Upload, error) {
	c, err := s.uploader(r, orgSlug)
	if err != nil {
		return nil, document.Upload{}, err
	}
	u, err := s.cowork.Upload(r.Context(), c.org, c.user.GRN.String(), id)
	if err != nil {
		return nil, document.Upload{}, err
	}
	if u.New {
		return c, u, s.mayUnder(r, c, u.Parent, org.ActionDocumentWrite)
	}
	// An upload that made its page may be asked about before the policy
	// service knows the page.
	page, err := documentGRN(c.org, u.Page)
	if err == nil {
		err = s.awaitMarks(r.Context(), c.org.String(), policyfeed.Entity{Type: policyfeed.DocumentType, ID: page.String()})
	}
	if err != nil {
		return nil, document.Upload{}, err
	}
	return c, u, s.mayOn(r, c, u.Page, org.ActionDocumentWrite)
}

func uploadToAPI(u document.Upload) apigen.CoworkUpload {
	return apigen.CoworkUpload{Id: u.ID, Size: u.Size, PartSize: cowork.PieceSize, Parts: u.Parts, ExpiresAt: u.ExpiresAt}
}

// StartCoworkUpload reserves the room of a file about to be sent.
func (s *Server) StartCoworkUpload(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.uploader(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkUploadDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d := document.UploadDraft{Name: body.Name, Size: body.Size, Parent: chatQuery(body.Parent), Page: chatQuery(body.Page)}
	if body.Version != nil {
		d.Version = *body.Version
	}
	if d, err = d.Check(); err != nil {
		writeError(w, err)
		return
	}
	if d.Page != "" {
		err = s.mayOn(r, c, d.Page, org.ActionDocumentWrite)
	} else {
		err = s.mayUnder(r, c, d.Parent, org.ActionDocumentWrite)
	}
	if err == nil {
		err = s.admitBot(r.Context(), c)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	u, err := s.cowork.StartUpload(r.Context(), c.org, c.user.GRN.String(), d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, uploadToAPI(u))
}

// GetCoworkUpload reads an upload and the parts it holds.
func (s *Server) GetCoworkUpload(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkUploadID) {
	_, u, err := s.uploadCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, uploadToAPI(u))
}

// CancelCoworkUpload gives an upload up. Whoever started it may, with
// its page closed to them or gone, and so may an owner or an admin of
// the organization: the room it reserves is theirs to take back.
func (s *Server) CancelCoworkUpload(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkUploadID) {
	c, err := s.uploader(r, orgSlug)
	if err == nil {
		err = s.cancelUpload(r.Context(), c, id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cancelUpload cancels the upload id for c. Anyone else's is unknown to
// those who do not manage the organization, a bot and a delegated token
// among them.
func (s *Server) cancelUpload(ctx context.Context, c *caller, id string) error {
	err := s.cowork.CancelUpload(ctx, c.org, c.user.GRN.String(), id)
	if !errors.Is(err, document.ErrUploadUnknown) || !c.user.OnBehalfOf.IsZero() || isRegisteredBot(c.user) {
		return err
	}
	m, lookup := s.orgs.GetMember(ctx, c.org, c.user.GRN)
	if lookup != nil {
		return lookup
	}
	if m.Role != org.RoleOwner && m.Role != org.RoleAdmin {
		return err
	}
	return s.cowork.CancelAnyUpload(ctx, c.org, id)
}

// PutCoworkUploadPart keeps one part of an upload.
func (s *Server) PutCoworkUploadPart(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkUploadID, part int) {
	c, u, err := s.uploadCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	size, ok := cowork.PieceLen(u.Size, part)
	if !ok || r.ContentLength >= 0 && r.ContentLength != int64(size) {
		writeError(w, cowork.ErrUploadPart)
		return
	}
	release, err := s.holdPiece(c, document.Sending)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	data, err := readPart(w, r, size)
	if err == nil {
		err = s.cowork.PutUploadPart(r.Context(), c.org, c.user.GRN.String(), id, part, data)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readPart reads a body of size bytes and no other length.
func readPart(w http.ResponseWriter, r *http.Request, size int) ([]byte, error) {
	allowBody(w)
	data := make([]byte, size)
	if _, err := io.ReadFull(r.Body, data); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, cowork.ErrUploadPart
		}
		return nil, errorx.Wrap(err, "request body", errorx.KindInvalidArgument)
	}
	if n, _ := io.ReadFull(r.Body, make([]byte, 1)); n > 0 {
		return nil, cowork.ErrUploadPart
	}
	return data, nil
}

// allowBody gives the body of a file or a part pieceTime from now. A
// writer with no connection, a test's, has no deadline to move.
func allowBody(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(pieceTime))
}

// holdPiece takes a place for a piece of c in memory.
func (s *Server) holdPiece(c *caller, way document.Way) (release func(), err error) {
	return s.cowork.HoldPiece(way, c.org, c.user.GRN.String())
}

// readFile reads a whole file c sends in one request, held to
// document.MaxFileBytes by the store.
func (s *Server) readFile(w http.ResponseWriter, r *http.Request, c *caller) (data []byte, release func(), err error) {
	if release, err = s.holdPiece(c, document.Sending); err != nil {
		return nil, nil, err
	}
	allowBody(w)
	data, err = io.ReadAll(http.MaxBytesReader(w, r.Body, document.MaxFileBytes))
	if err != nil {
		release()
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, nil, document.TooLarge(document.MaxFileBytes)
		}
		return nil, nil, errorx.Wrap(err, "request body", errorx.KindInvalidArgument)
	}
	return data, release, nil
}

// FinishCoworkUpload makes the page or its version from an upload.
func (s *Server) FinishCoworkUpload(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkUploadID) {
	c, u, err := s.uploadCall(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	release, err := s.holdPiece(c, document.Sending)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	ctx, raised := s.recording(r.Context())
	n, err := s.cowork.FinishUpload(ctx, c.org, c.user.GRN.String(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	// A new page is read and its upload's end sent again only once the
	// policy service knows it.
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	if !tells(c.user) {
		// The name is what the caller sent, unless the page has another
		// file by now.
		x := said{parent: u.Parent}
		if n.File != nil && n.File.ID == u.ID {
			x.title = &n.File.Name
		}
		page := x.page(n)
		page.Kind = apigen.CoworkPageKind(document.NodeFile)
		writeJSON(w, http.StatusOK, page)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{})
}

// ViewCoworkFile refuses: a file is shown from a host of its own, and
// this garam has none.
func (s *Server) ViewCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	if _, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id); err != nil {
		writeError(w, err)
		return
	}
	writeError(w, errViewUnconfigured)
}

// GetCoworkFile downloads a file node's file. Whatever type it claims,
// it is served as opaque bytes and never rendered.
func (s *Server) GetCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.GetCoworkFileParams) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	release, err := s.holdPiece(c, document.Receiving)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	n, pieces, err := s.cowork.File(r.Context(), c.org, id)
	if err == nil && params.Version != nil && *params.Version != n.Version {
		err = errOlderFile
		if *params.Version < 1 || *params.Version > n.Version {
			err = document.ErrVersion
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	// The headers wait for the first piece, so a file that is not read
	// at all is refused.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	begun := false
	for data, err := range pieces {
		if err != nil {
			// Once begun, the answer ends short of the length it named.
			if !begun {
				writeError(w, err)
			}
			return
		}
		if !begun {
			fileHeaders(w, n)
			begun = true
		}
		_ = rc.SetWriteDeadline(time.Now().Add(pieceTime))
		if _, err := w.Write(data); err != nil {
			return
		}
		// The next piece is read once this one has left.
		if err := rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return
		}
	}
	if !begun {
		fileHeaders(w, n)
	}
}

func fileHeaders(w http.ResponseWriter, n document.Node) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(n.File.Bytes))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(n)}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
}

// fileName is what a file is saved as: its own name, or its page's
// title where it was kept without one.
func fileName(n document.Node) string {
	if n.File.Name != "" {
		return n.File.Name
	}
	return n.Title
}

func coworkFileToAPI(f *document.FileInfo) *apigen.CoworkFile {
	if f == nil {
		return nil
	}
	return &apigen.CoworkFile{MediaType: f.MediaType, Bytes: f.Bytes, Name: optional(f.Name)}
}

func filesUsageToAPI(u document.FilesUsage) *apigen.CoworkFilesUsage {
	return &apigen.CoworkFilesUsage{
		Available: u.Available, Used: u.Used, Reserved: u.Reserved, Returning: u.Returning, ReturnsAt: u.ReturnsAt,
		Limit: u.Limit, FileLimit: u.FileLimit,
	}
}
