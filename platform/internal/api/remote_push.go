package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/device"
)

// PutMyRemotePushToken keeps where the phone the session claimed is
// woken. Nothing answered holds the token.
func (s *Server) PutMyRemotePushToken(w http.ResponseWriter, r *http.Request, id apigen.RemoteDeviceIdPath) {
	current, claimed, err := s.remoteAs(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemotePushToken
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	err = s.remote.service.RegisterPush(r.Context(), current.user.GRN, current.session.ID, claimed,
		device.PushToken{Platform: device.Platform(body.Platform), Token: body.Token, Language: string(body.Language)})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteMyRemotePushToken forgets where the phone the session claimed is
// woken.
func (s *Server) DeleteMyRemotePushToken(w http.ResponseWriter, r *http.Request, id apigen.RemoteDeviceIdPath) {
	current, claimed, err := s.remoteAs(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.remote.service.DropPush(r.Context(), current.user.GRN, current.session.ID, claimed); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
