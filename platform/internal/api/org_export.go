package api

import (
	"context"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithOrgExports sets what prepares and hands over companies' data
// (ADR-0479). Without it, or with nil, its routes answer
// org_export_unconfigured.
func (s *Server) WithOrgExports(exports orgexport.Service) *Server {
	s.orgExports = exports
	return s
}

// errBrowserAlone refuses a session of a program, or a token, what an
// owner does in person.
var errBrowserAlone = errorx.New(errorx.KindPermissionDenied, "this is done by an owner in a browser")

// ownersSession answers the browser's session of an owner of orgGRN, for
// what an owner does in person (ADR-0479 decision 2). No bearer is taken,
// whatever it names, and no other kind's token in the cookie, so that no
// program takes it with a session it found. How long ago its person
// signed in is asked by [freshlySignedIn].
func (s *Server) ownersSession(r *http.Request, orgGRN grn.GRN) (signedIn, *caller, error) {
	if _, bearer, _ := presentedSession(r); bearer {
		return signedIn{}, nil, errBrowserAlone
	}
	current, err := s.currentSession(r)
	if err != nil {
		return signedIn{}, nil, err
	}
	if current.session.Kind != authn.SessionBrowser {
		return signedIn{}, nil, errBrowserAlone
	}
	c, err := s.ownerIn(r, orgGRN, current.user)
	return current, c, err
}

// freshlySignedIn refuses a session whose person signed in longer ago
// than an act in person allows.
func freshlySignedIn(current signedIn) error {
	if time.Since(current.session.SignedInAt) > user.FreshSignIn {
		return errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: user.ReasonSignInAgain},
			"sign in again to prepare or download the company's data")
	}
	return nil
}

// ownerIn answers u as an owner of orgGRN. The organization's permits are
// left out of the question, so the role alone answers it (ADR-0473
// decision 3).
func (s *Server) ownerIn(r *http.Request, orgGRN grn.GRN, u *user.User) (*caller, error) {
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return nil, err
	}
	q := partiesOf(u)
	q.Action, q.Resource, q.WithoutPermits = org.ActionOrgDelete, orgGRN, true
	allowed, err := s.decides(r, q)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return c, nil
}

// exportsOwner answers an owner of orgSlug in any session of theirs, for
// what every owner may do with every download.
func (s *Server) exportsOwner(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.ownerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if s.orgExports == nil {
		return nil, orgexport.ErrUnconfigured
	}
	return c, nil
}

// PrepareOrgExport asks for a file of the company's data.
func (s *Server) PrepareOrgExport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	current, c, err := s.ownersSession(r, orgGRN(orgSlug))
	if err == nil {
		err = freshlySignedIn(current)
	}
	if err == nil && s.orgExports == nil {
		err = orgexport.ErrUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	e, err := s.orgExports.Prepare(r.Context(), c.org, c.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, orgExportToAPI(e, map[string]string{c.user.GRN.String(): c.user.Nickname}))
}

// ListOrgExports lists the downloads of a company's data, newest first.
func (s *Server) ListOrgExports(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgExportsParams) {
	c, err := s.exportsOwner(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	exports, err := s.orgExports.List(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	exports, next := listfilter.Cut(exports, p, func(e orgexport.Export) listfilter.Cursor { return listfilter.At(e.AskedAt, e.ID) })
	names, err := s.askersOf(r.Context(), exports)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrgExportPage{Exports: make([]apigen.OrgExport, len(exports)), NextPageToken: next}
	for i, e := range exports {
		out.Exports[i] = orgExportToAPI(e, names)
	}
	writeJSON(w, http.StatusOK, out)
}

// askersOf answers the names of who asked for exports, by GRN. One whose
// account is gone has none.
func (s *Server) askersOf(ctx context.Context, exports []orgexport.Export) (map[string]string, error) {
	var grns []grn.GRN
	seen := map[grn.GRN]bool{}
	for _, e := range exports {
		if !seen[e.AskedBy] {
			seen[e.AskedBy] = true
			grns = append(grns, e.AskedBy)
		}
	}
	users, err := s.users.ListByGRNs(ctx, grns)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(users))
	for _, u := range users {
		names[u.GRN.String()] = u.Nickname
	}
	return names, nil
}

// ListOrgExportPassed lists what could not be put in a download. The
// title of a page is answered where the caller may read it.
func (s *Server) ListOrgExportPassed(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrgExportId, params apigen.ListOrgExportPassedParams) {
	c, err := s.exportsOwner(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := s.orgExports.Passed(r.Context(), c.org, id, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	items, next := listfilter.Cut(items, p, func(i orgexport.Item) listfilter.Cursor { return listfilter.Cursor{Key: i.Kind, ID: i.ID} })
	titles := s.passedTitles(r, c, items)
	out := apigen.OrgExportPassedPage{Passed: make([]apigen.OrgExportPassed, len(items)), NextPageToken: next}
	for i, item := range items {
		out.Passed[i] = apigen.OrgExportPassed{Kind: apigen.OrgExportPassedKind(item.Kind), Id: item.ID, Link: optional(item.Link(c.org)), Title: optional(titles[item])}
	}
	writeJSON(w, http.StatusOK, out)
}

// passedTitles answers the titles of the pages items are or are on, of
// those that c may read. One that does not open has none, and a task has
// none, since who runs a company reads no task by that.
func (s *Server) passedTitles(r *http.Request, c *caller, items []orgexport.Item) map[orgexport.Item]string {
	pages := map[string][]orgexport.Item{}
	var ids []string
	for _, item := range items {
		page := item.ID
		switch {
		case item.Kind == orgexport.KindTask:
			continue
		case item.Kind == orgexport.KindComment && item.On.ServiceType != serviceTypeDocument:
			continue
		case item.Kind == orgexport.KindComment:
			page = item.On.Identifier
		}
		if pages[page] == nil {
			ids = append(ids, page)
		}
		pages[page] = append(pages[page], item)
	}
	out := map[orgexport.Item]string{}
	if s.cowork == nil {
		return out
	}
	readable, err := visible(s, r, c, org.ActionDocumentRead, ids, func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return out
	}
	for _, id := range readable {
		trail, err := s.cowork.Trail(r.Context(), c.org, id)
		if err != nil || len(trail) == 0 {
			continue
		}
		for _, item := range pages[id] {
			out[item] = trail[len(trail)-1].Title
		}
	}
	return out
}

// CancelOrgExport ends a download that is being prepared.
func (s *Server) CancelOrgExport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrgExportId) {
	s.endOrgExport(w, r, orgSlug, id, orgexport.Service.Cancel)
}

// DeleteOrgExport deletes a download that is ready.
func (s *Server) DeleteOrgExport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrgExportId) {
	s.endOrgExport(w, r, orgSlug, id, orgexport.Service.Delete)
}

func (s *Server) endOrgExport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id string,
	end func(orgexport.Service, context.Context, grn.GRN, string) error) {
	c, err := s.exportsOwner(r, orgSlug)
	if err == nil {
		err = end(s.orgExports, r.Context(), c.org, id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DownloadOrgExport answers the file to the owner who prepared it, whole,
// and cuts the connection where the file ends or its reader stops being
// who may read it. The time since the sign-in is asked at the beginning
// alone.
func (s *Server) DownloadOrgExport(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.OrgExportId) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")

	c, e, err := s.downloadable(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	// One piece of it is in memory at a time, as of a page's file.
	release, err := s.holdPiece(r, c, document.Receiving)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	token, _, _ := presentedSession(r)
	size, pieces, err := s.orgExports.Download(r.Context(), c.org, c.user.GRN, id, func(ctx context.Context) error {
		_, err := s.sessions.Get(ctx, token)
		if err != nil && !errorx.IsKind(err, errorx.KindUnavailable) {
			return errorx.Wrap(err, "session", errorx.KindUnauthenticated)
		}
		return err
	})
	if err != nil {
		writeError(w, err)
		return
	}
	sendPieces(w, size, func() {
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Length", strconv.FormatInt(size, 10))
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": orgExportName(orgSlug, e)}))
	}, pieces)
}

// downloadable answers the download id where the caller may begin to
// read it now.
func (s *Server) downloadable(r *http.Request, orgSlug, id string) (*caller, orgexport.Export, error) {
	current, c, err := s.ownersSession(r, orgGRN(orgSlug))
	if err != nil {
		return nil, orgexport.Export{}, err
	}
	if s.orgExports == nil {
		return nil, orgexport.Export{}, orgexport.ErrUnconfigured
	}
	e, err := s.orgExports.Get(r.Context(), c.org, id)
	switch {
	case err != nil:
		return nil, orgexport.Export{}, err
	case e.AskedBy != c.user.GRN:
		return nil, orgexport.Export{}, orgexport.ErrNotAsker
	}
	if err := freshlySignedIn(current); err != nil {
		return nil, orgexport.Export{}, err
	}
	if e.State != orgexport.Ready || e.ReadyAt == nil {
		return nil, orgexport.Export{}, orgexport.ErrState
	}
	return c, e, nil
}

// orgExportName is what a browser saves the file as.
func orgExportName(orgSlug string, e orgexport.Export) string {
	return strings.Join([]string{"garam", orgSlug, e.ReadyAt.UTC().Format(time.DateOnly)}, "-") + ".zip"
}

func orgExportToAPI(e orgexport.Export, names map[string]string) apigen.OrgExport {
	by := e.AskedBy.String()
	out := apigen.OrgExport{
		Id: e.ID, State: apigen.OrgExportState(e.State), RequestedAt: e.AskedAt.UTC(),
		RequestedBy: apigen.OrgPerson{Grn: by, Name: optional(names[by])},
		StartedAt:   utc(e.StartedAt), ReadyAt: utc(e.ReadyAt),
	}
	switch e.State {
	case orgexport.Failed:
		out.FailedAt = utc(e.EndedAt)
	case orgexport.Canceled:
		out.CanceledAt = utc(e.EndedAt)
	case orgexport.Deleted:
		out.DeletedAt = utc(e.EndedAt)
	}
	if goes, ok := e.GoesAt(); ok {
		out.ExpiresAt = utc(&goes)
	}
	if e.ReadyAt != nil {
		passed := int64(e.Passed)
		out.Size, out.PassedCount = &e.Size, &passed
	}
	return out
}
