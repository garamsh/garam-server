package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// SendMyRemoteEnvelope keeps a sealed envelope of the device the
// caller's session claimed. Nothing of it is put into an error.
func (s *Server) SendMyRemoteEnvelope(w http.ResponseWriter, r *http.Request) {
	current, from, err := s.remoteClaimed(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteEnvelopeSend
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	head, ok := bytesOf(body.Envelope.Head)
	signature, signed := bytesOf(body.Envelope.Signature)
	ciphertext, sealed := bytesOf(body.Envelope.Ciphertext)
	if !ok || !signed || !sealed {
		writeError(w, remoteRefused(remote.ErrForm, "remote.envelope"))
		return
	}
	envelope := remote.Envelope{Head: head, Signature: signature, Ciphertext: ciphertext}
	wake := body.Wake != nil && *body.Wake
	err = s.remote.service.Send(r.Context(), current.user.GRN, current.session.ID, from, envelope, wake)
	if err != nil {
		writeError(w, remoteRefused(err, "remote.envelope"))
		return
	}
	var said remote.Head
	if err := json.Unmarshal(envelope.Head, &said); err != nil {
		writeError(w, errorx.Wrap(err, "envelope head", errorx.KindInternal))
		return
	}
	// Nothing of a push is waited for, and none failing shows here.
	if wake && s.remote.wakes != nil {
		s.remote.wakes.Ask(current.user.GRN, said.From, said.To)
	}
	state, err := s.recipientState(r.Context(), current.user.GRN, said.To)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.RemoteEnvelopeState{State: state})
}

// recipientState is sent where the stream of the device to is open.
func (s *Server) recipientState(
	ctx context.Context, owner grn.GRN, to remote.Hash,
) (apigen.RemoteEnvelopeStateState, error) {
	present, err := s.remote.service.Presences(ctx, owner)
	if err != nil {
		return "", err
	}
	for _, one := range present {
		if one.Device == to && one.Connected {
			return apigen.RemoteEnvelopeStateStateSent, nil
		}
	}
	return apigen.RemoteEnvelopeStateStateWaiting, nil
}

// envelopesTakenAtMost is how many envelopes one request names.
const envelopesTakenAtMost = 200

// TookMyRemoteEnvelopes deletes what the device says it took.
func (s *Server) TookMyRemoteEnvelopes(w http.ResponseWriter, r *http.Request, path apigen.RemoteDeviceIdPath) {
	current, id, err := s.remoteAs(r, path)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteTaken
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if len(body.Envelopes) > envelopesTakenAtMost {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "too many envelopes are named at once"))
		return
	}
	taken := make([]device.Taken, 0, len(body.Envelopes))
	for _, named := range body.Envelopes {
		// One whose name cannot be an envelope's names none held.
		from, ok := hashOf(named.From)
		hash, hashed := hashOf(named.CiphertextHash)
		if !ok || !hashed || !named.Class.Valid() {
			continue
		}
		taken = append(taken, device.Taken{
			From: from, Class: remote.Class(named.Class), Number: named.Number, CiphertextHash: hash})
	}
	if err := s.remote.service.Take(r.Context(), current.user.GRN, id, taken); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approvalID reads the ID of an approval.
func approvalID(text string) (remote.RandomID, bool) {
	var id remote.RandomID
	read, ok := bytesOf(text)
	if !ok || len(read) != len(id) {
		return id, false
	}
	copy(id[:], read)
	return id, true
}

func approvalToAPI(a device.Approval) apigen.RemoteApproval {
	out := apigen.RemoteApproval{
		Approval: base64.RawURLEncoding.EncodeToString(a.ID[:]),
		Way:      apigen.RemoteApprovalWay(a.Way), EndsAt: a.Ends,
	}
	value := func(held []byte) *string {
		if held == nil {
			return nil
		}
		text := base64.RawURLEncoding.EncodeToString(held)
		return &text
	}
	offer := func(held *remote.Signed) *apigen.RemoteSignedDocument {
		if held == nil {
			return nil
		}
		signed := signedToAPI(*held)
		return &signed
	}
	if a.Adds != "" {
		adds := apigen.RemoteApprovalAdds(a.Adds)
		out.Adds = &adds
	}
	out.Commitment, out.Proof = value(a.Commitment), value(a.Proof)
	out.ListedOffer, out.NewOffer = offer(a.ListedOffer), offer(a.NewOffer)
	return out
}

// BeginMyRemoteApproval opens an approval from the session of a listed
// device that signs entries, which a browser does not.
func (s *Server) BeginMyRemoteApproval(w http.ResponseWriter, r *http.Request) {
	current, from, err := s.remoteClaimed(r)
	if err != nil {
		writeError(w, err)
		return
	}
	listed, err := s.remote.service.ListedDevice(r.Context(), current.user.GRN, from)
	if err == nil && listed.Kind == remote.KindBrowser {
		err = device.ErrOtherDevice
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteApprovalBegin
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	id, ok := approvalID(body.Approval)
	if !ok {
		writeError(w, device.ErrPartForm)
		return
	}
	var adds remote.Kind
	if body.Adds != nil {
		// One that is said is one of the three: empty is not absent.
		if adds = remote.Kind(*body.Adds); adds == "" {
			writeError(w, device.ErrAdds)
			return
		}
	}
	var asker string
	if body.For != nil {
		// One that is said is a session: empty is not absent.
		if asker = *body.For; asker == "" {
			writeError(w, device.ErrAskForm)
			return
		}
	}
	begun, err := s.remote.service.BeginApproval(r.Context(), current.user.GRN, id, remote.Way(body.Way), adds, asker)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, approvalToAPI(begun))
}

// GetMyOpenRemoteApproval answers the open approval, which the new
// device, listed by none yet, finds it by.
func (s *Server) GetMyOpenRemoteApproval(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	open, err := s.remote.service.OpenApproval(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, approvalToAPI(open))
}

// EndMyRemoteApproval ends an approval, which may be over already.
func (s *Server) EndMyRemoteApproval(w http.ResponseWriter, r *http.Request, approval apigen.RemoteApprovalId) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if id, ok := approvalID(approval); ok {
		if err := s.remote.service.EndApproval(r.Context(), current.user.GRN, id); err != nil {
			writeError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// PutMyRemoteApprovalPart gives one part of the open approval.
func (s *Server) PutMyRemoteApprovalPart(
	w http.ResponseWriter, r *http.Request,
	approval apigen.RemoteApprovalId, part apigen.PutMyRemoteApprovalPartParamsPart,
) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	id, ok := approvalID(approval)
	if !ok {
		writeError(w, device.ErrApprovalOver)
		return
	}
	var body apigen.RemoteApprovalPart
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var value device.PartValue
	if body.Document != nil {
		offer, err := signedOf(*body.Document)
		if err != nil {
			writeError(w, device.ErrPartForm)
			return
		}
		value.Offer = &offer
	}
	if body.Value != nil {
		if value.Value, ok = bytesOf(*body.Value); !ok {
			writeError(w, device.ErrPartForm)
			return
		}
	}
	given, err := s.remote.service.GivePart(
		r.Context(), current.user.GRN, id, device.Part(part), value, current.session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, approvalToAPI(given))
}
