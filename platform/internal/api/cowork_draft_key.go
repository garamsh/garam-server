package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

var (
	errDraftKeysUnconfigured = errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	errDraftKeyByBrowser     = errorx.New(errorx.KindPermissionDenied, "a draft key is answered to a browser session alone")
)

// WithDraftKeys gives the server the keys browsers seal unsaved writing
// with (ADR-0440). Without them none is answered.
func (s *Server) WithDraftKeys(keys document.DraftKeys) *Server {
	s.draftKeys = keys
	return s
}

// MakeCoworkDraftKey answers the caller's own draft key to their
// browser session. A session alone is read, so no bot's credential
// reaches it, and nothing in the request names whose key it is.
func (s *Server) MakeCoworkDraftKey(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	// A refusal is kept by nothing either.
	w.Header().Set("Cache-Control", "no-store")
	current, err := s.currentSession(r)
	if err == nil && current.session.Kind != authn.SessionBrowser {
		err = errDraftKeyByBrowser
	}
	if err != nil {
		writeError(w, err)
		return
	}
	in := orgGRN(orgSlug)
	if err := s.authorize(r, in, current.user, org.ActionDocumentRead); err != nil {
		writeError(w, err)
		return
	}
	if s.draftKeys == nil {
		writeError(w, errDraftKeysUnconfigured)
		return
	}
	key, err := s.draftKeys.DraftKey(r.Context(), in, current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkDraftKey{Key: key})
}
