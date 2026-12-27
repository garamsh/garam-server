package api

import (
	"encoding/json"
	"errors"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/remote"
)

// ListMyRemoteDevices answers what garam knows of each listed device.
func (s *Server) ListMyRemoteDevices(
	w http.ResponseWriter, r *http.Request, params apigen.ListMyRemoteDevicesParams,
) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	page, before, err := countedPage(params.PageSize, params.PageToken, remoteDevicesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	listed, err := s.remote.service.Devices(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	released, err := s.remote.service.Leavings(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	present, err := s.remote.service.Presences(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	heard := map[remote.Hash]apigen.RemoteDevicePresence{}
	for _, one := range present {
		heard[one.Device] = presenceToAPI(one)
	}
	left := map[remote.Hash]remote.Signed{}
	for _, leaving := range released {
		var said remote.Leaving
		if err := json.Unmarshal(leaving.Document, &said); err != nil {
			writeError(w, err)
			return
		}
		left[said.Device] = leaving
	}
	out := apigen.RemoteDevicePage{Devices: []apigen.RemoteDeviceState{}}
	listed = listed[min(before, int64(len(listed))):]
	if len(listed) > page.Size {
		listed = listed[:page.Size]
		out.NextPageToken = countToken(before + int64(page.Size))
	}
	for _, one := range listed {
		state := apigen.RemoteDeviceState{Device: one.ID.String(), KeyDocument: signedToAPI(one.Keys.Signed)}
		if said, ok := heard[one.ID]; ok {
			state.Connected, state.LastConnectedAt = said.Connected, said.LastConnectedAt
		}
		if leaving, ok := left[one.ID]; ok {
			signed := signedToAPI(leaving)
			state.Leaving = &signed
		}
		out.Devices = append(out.Devices, state)
	}
	writeJSON(w, http.StatusOK, out)
}

// ClaimMyRemoteDevice makes the caller's session that of the device
// whose identity key signed the claim.
func (s *Server) ClaimMyRemoteDevice(w http.ResponseWriter, r *http.Request, path apigen.RemoteDeviceIdPath) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	claim, err := signedBody(r)
	if err != nil {
		writeError(w, remoteRefused(err, "remote.claim"))
		return
	}
	// The library reads that the device the claim names signed it, so
	// that device is the path's where the two are the same.
	var said remote.Claim
	if json.Unmarshal(claim.Document, &said) != nil || said.Device.String() != path {
		writeError(w, remoteRefused(remote.ErrClaim, "remote.claim"))
		return
	}
	// Only a browser's device is claimed from a browser's session.
	if current.session.Key == "" {
		listed, err := s.remote.service.ListedDevice(r.Context(), current.user.GRN, said.Device)
		switch {
		case errors.Is(err, device.ErrUnknownDevice):
		case err != nil:
			writeError(w, err)
			return
		case listed.Kind != remote.KindBrowser:
			writeError(w, errNotAnApps)
			return
		}
	}
	_, err = s.remote.service.Claim(r.Context(), current.user.GRN, current.session.ID, claim)
	if errors.Is(err, remote.ErrDeviceUnknown) || errors.Is(err, device.ErrNoList) {
		err = device.ErrUnknownDevice
	}
	if err != nil {
		writeError(w, remoteRefused(err, "remote.claim"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PutMyRemoteKeyDocument keeps the newest key document of the device
// the caller's session claimed.
func (s *Server) PutMyRemoteKeyDocument(w http.ResponseWriter, r *http.Request, path apigen.RemoteDeviceIdPath) {
	current, id, err := s.remoteAs(r, path)
	if err != nil {
		writeError(w, err)
		return
	}
	next, err := signedBody(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.remote.service.PutKeyDocument(r.Context(), current.user.GRN, id, next); err != nil {
		writeError(w, remoteRefused(err, "remote.entry"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PutMyRemoteLeaving keeps a browser's leaving until its session signs
// out.
func (s *Server) PutMyRemoteLeaving(w http.ResponseWriter, r *http.Request, path apigen.RemoteDeviceIdPath) {
	// The session the leaving is released by is the browser's own.
	current, id, err := s.remoteAs(r, path)
	if err != nil {
		writeError(w, err)
		return
	}
	leaving, err := signedBody(r)
	if err != nil {
		writeError(w, remoteRefused(err, "remote.leaving"))
		return
	}
	if err := s.remote.service.KeepLeaving(r.Context(), current.user.GRN, current.session.ID, id, leaving); err != nil {
		writeError(w, remoteRefused(err, "remote.leaving"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// LeaveRemote takes a browser out by its signed leaving alone. The
// answer tells nothing of whether it did.
func (s *Server) LeaveRemote(w http.ResponseWriter, r *http.Request) {
	if err := s.remote.leavings.take(s.cfg.Proxies.clientOf(r)); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteSignedDocument
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if leaving, err := signedOf(body); err == nil {
		if _, _, _, err := s.remote.service.Leave(r.Context(), leaving); err != nil {
			writeError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
