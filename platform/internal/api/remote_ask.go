package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How long a request waits for its PC's answer.
const RemoteAskWait = 5 * time.Second

// remoteApp is remoteSession of an app, which a browser's session is not.
func (s *Server) remoteApp(r *http.Request) (signedIn, error) {
	current, err := s.remoteSession(r)
	if err == nil && current.session.Key == "" {
		err = errNotAnApps
	}
	return current, err
}

// StreamMyRemoteRequests holds the caller's PC, which has remote use off,
// where a request reaches it. It says nothing but those requests.
func (s *Server) StreamMyRemoteRequests(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteApp(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	owner, session := current.user.GRN, current.session.ID
	release, ok := s.remote.open.hold(owner)
	if !ok {
		writeError(w, errTooManyDeviceStreams)
		return
	}
	defer release()
	// Followed before the PC can be seen, so that no request is missed.
	notes, stop := s.remote.streams.Asks.Follow(owner)
	defer stop()
	name, err := s.remote.service.OpenAskStream(r.Context(), owner, session)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), presenceWriteTime)
		defer cancel()
		if err := s.remote.service.CloseAskStream(ctx, owner, session, name); err != nil {
			slog.WarnContext(ctx, "a request stream was not noted as closed", slog.String("error", err.Error()))
		}
	}()
	out, err := openEventStream(w)
	if err != nil {
		return
	}
	beat := time.NewTicker(s.remote.streams.AskBeat)
	defer beat.Stop()
	expired := time.NewTimer(time.Until(current.session.ExpiresAt))
	defer expired.Stop()
	for {
		var note device.AskNote
		select {
		case <-r.Context().Done():
			return
		case <-s.remote.streams.Stopping:
			return
		case <-expired.C:
			return
		case note = <-notes:
			if note.Answer != "" || note.To != session {
				continue
			}
		case <-beat.C:
		}
		// The session may have ended, or a newer stream taken this one's
		// place.
		if _, err := s.remoteApp(r); err != nil {
			return
		}
		mine, err := s.remote.service.BeatAskStream(r.Context(), owner, session, name)
		if err != nil || !mine {
			return
		}
		if note.Ask == "" {
			err = out.send(keepAliveComment)
		} else {
			err = out.event("ask", askToAPI(note))
		}
		if err != nil {
			return
		}
	}
}

func askToAPI(note device.AskNote) apigen.RemoteAsk {
	out := apigen.RemoteAsk{Ask: note.Ask, Way: apigen.RemoteAskWay(note.Way), Session: note.Session}
	if note.Name != "" {
		out.Name = &note.Name
	}
	return out
}

// sessionNames are what owner's sessions call their devices.
func (s *Server) sessionNames(ctx context.Context, owner grn.GRN) (map[string]string, error) {
	held, err := s.sessions.List(ctx, owner)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(held))
	for _, one := range held {
		name := one.DeviceName
		if name == "" {
			name = one.Name
		}
		names[one.ID] = device.OutsideName(name)
	}
	return names, nil
}

// ListMyRemoteAskablePcs answers the PCs with remote use off that hold
// their stream for requests.
func (s *Server) ListMyRemoteAskablePcs(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteApp(r)
	if err != nil {
		writeError(w, err)
		return
	}
	open, err := s.remote.service.AskStreams(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	names, err := s.sessionNames(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.RemoteAskablePcs{Pcs: []apigen.RemoteAskablePc{}}
	for _, one := range open {
		name, live := names[one.Session]
		if !live || one.Session == current.session.ID {
			continue
		}
		pc := apigen.RemoteAskablePc{Session: one.Session}
		if name != "" {
			pc.Name = &name
		}
		if one.Device != nil {
			id := one.Device.String()
			pc.Device = &id
		}
		out.Pcs = append(out.Pcs, pc)
	}
	writeJSON(w, http.StatusOK, out)
}

// askIDOf reads the ID of a request: 16 bytes in base64url.
func askIDOf(text string) bool {
	read, ok := bytesOf(text)
	return ok && len(read) == 16
}

// AskMyRemotePc hands a request to one PC and answers what it did.
func (s *Server) AskMyRemotePc(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteApp(r)
	if err != nil {
		writeError(w, err)
		return
	}
	owner, session := current.user.GRN, current.session.ID
	_, err = s.remote.service.SessionDevice(r.Context(), owner, session)
	if err == nil {
		err = device.ErrListed
	}
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		err = nil
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteAskBegin
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !askIDOf(body.Ask) || remote.Way(body.Way) != remote.WayQR || (body.Device == nil) == (body.Session == nil) {
		writeError(w, device.ErrAskForm)
		return
	}
	// to is the stream the request goes to, and pc the PC it is counted of.
	var to, pc string
	if body.Device != nil {
		id, ok := hashOf(*body.Device)
		if !ok {
			writeError(w, device.ErrUnknownDevice)
			return
		}
		to, err = s.remote.service.AskTarget(r.Context(), owner, id)
		pc = id.String()
	} else {
		to, pc, err = s.askableSession(r.Context(), owner, *body.Session)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	names, err := s.sessionNames(r.Context(), owner)
	if err != nil {
		writeError(w, err)
		return
	}
	// Followed before the request is sent, so that no answer is missed.
	notes, stop := s.remote.streams.Asks.Follow(owner)
	defer stop()
	err = s.remote.service.SendAsk(r.Context(), owner, pc, device.AskNote{Owner: owner.String(), Ask: body.Ask,
		To: to, Way: string(body.Way), Name: names[session], Session: session})
	if err != nil {
		writeError(w, err)
		return
	}
	over := time.NewTimer(s.remote.streams.AskWait)
	defer over.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.remote.streams.Stopping:
			writeError(w, device.ErrPCOff)
			return
		case <-over.C:
			writeError(w, device.ErrPCOff)
			return
		case note := <-notes:
			// Only what the PC that was asked says of this request.
			if note.Answer == "" || note.Ask != body.Ask || (note.Session != to && note.Device != to) {
				continue
			}
			writeJSON(w, http.StatusOK, apigen.RemoteAskAnswer{Answer: apigen.RemoteAskAnswerAnswer(note.Answer)})
			return
		}
	}
}

// askableSession is the stream and the count of the PC that session is,
// which holds its stream for requests. A listed one is counted as its
// device, whichever way it is named.
func (s *Server) askableSession(ctx context.Context, owner grn.GRN, session string) (string, string, error) {
	open, err := s.remote.service.AskStreams(ctx, owner)
	if err != nil {
		return "", "", err
	}
	for _, one := range open {
		if one.Session != session {
			continue
		}
		if one.Device != nil {
			return session, one.Device.String(), nil
		}
		return session, session, nil
	}
	return "", "", device.ErrPCOff
}

// AnswerMyRemoteAsk takes what a PC did with a request.
func (s *Server) AnswerMyRemoteAsk(w http.ResponseWriter, r *http.Request, ask apigen.RemoteAskId) {
	current, err := s.remoteApp(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.RemoteAskAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !askIDOf(ask) {
		writeError(w, device.ErrAskForm)
		return
	}
	owner := current.user.GRN
	note := device.AskNote{Owner: owner.String(), Ask: ask, Session: current.session.ID,
		Answer: string(body.Answer)}
	id, err := s.remote.service.SessionDevice(r.Context(), owner, current.session.ID)
	switch {
	case err == nil:
		note.Device = id.String()
	case !errorx.IsKind(err, errorx.KindPermissionDenied):
		writeError(w, err)
		return
	}
	if err := s.remote.service.SendAnswer(r.Context(), note); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
