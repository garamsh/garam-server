package api

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/errorx"
)

var errReaderFromABrowser = errorx.New(errorx.KindPermissionDenied, "no web page reads with this token")

// OpenMyRemoteReader gives the phone the session claimed the one token
// its notification extension reads with.
func (s *Server) OpenMyRemoteReader(w http.ResponseWriter, r *http.Request, id apigen.RemoteDeviceIdPath) {
	current, claimed, err := s.remoteAs(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	secret, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	token := device.ReaderPrefix + secret
	ends, err := s.remote.service.OpenReader(r.Context(), current.user.GRN, current.session.ID, claimed,
		authn.HashToken(token))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.RemoteReader{Token: token, ExpiresAt: ends.UTC()})
}

// ListRemoteWaiting answers what a phone was woken for to the holder of
// its reader token, which alone says which phone. No session opens it.
func (s *Server) ListRemoteWaiting(w http.ResponseWriter, r *http.Request) {
	if fromABrowser(r) {
		writeError(w, errReaderFromABrowser)
		return
	}
	token, bearer, ok := presentedSession(r)
	if !ok || !bearer {
		writeError(w, device.ErrReaderOver)
		return
	}
	woken, err := s.remote.service.ReadWoken(r.Context(), authn.HashToken(token), s.remote.opensTo)
	if errors.Is(err, device.ErrNotServed) {
		err = errNoRoute
	}
	if errors.Is(err, device.ErrReadTooOften) {
		w.Header().Set("Retry-After", "60")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.RemoteWaiting{Envelopes: []apigen.RemoteEnvelope{}}
	for _, one := range woken {
		out.Envelopes = append(out.Envelopes, apigen.RemoteEnvelope{
			Head:       base64.RawURLEncoding.EncodeToString(one.Head),
			Signature:  base64.RawURLEncoding.EncodeToString(one.Signature),
			Ciphertext: base64.RawURLEncoding.EncodeToString(one.Ciphertext),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// fromABrowser is whether a header only a web browser sends is there.
func fromABrowser(r *http.Request) bool {
	if r.Header.Get("Origin") != "" {
		return true
	}
	for name := range r.Header {
		if strings.HasPrefix(name, "Sec-Fetch-") {
			return true
		}
	}
	return false
}
