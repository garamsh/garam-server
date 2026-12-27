package api

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"sync"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How many devices' streams one process holds open, of one account and
// of all, and how often a device's stream writes and reads again where
// nothing announces a change.
const (
	StreamsOfAnAccount = 32
	streamsOfAProcess  = 4096
	RemoteBeat         = 30 * time.Second
)

var errTooManyDeviceStreams = errorx.New(errorx.KindResourceExhausted,
	"too many device streams are open; close one and open it again")

// openStreams counts the streams a process holds open.
type openStreams struct {
	mu  sync.Mutex
	of  map[grn.GRN]int
	all int
}

// hold takes one of owner's streams and answers what gives it back,
// false where no more may be held.
func (o *openStreams) hold(owner grn.GRN) (func(), bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.of[owner] >= StreamsOfAnAccount || o.all >= streamsOfAProcess {
		return nil, false
	}
	o.of[owner]++
	o.all++
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.all--
		if o.of[owner]--; o.of[owner] == 0 {
			delete(o.of, owner)
		}
	}, true
}

// deviceStream is what one stream of a device has said already.
type deviceStream struct {
	s     *Server
	out   eventWriter
	owner grn.GRN
	id    remote.Hash

	list remote.Hash
	// sent is each waiting envelope this stream wrote, as it was.
	sent map[device.Named]bool
	// keys is each device's key document as last told.
	keys     map[remote.Hash]string
	leavings map[string]bool
	present  map[remote.Hash]bool
}

// StreamMyRemoteDevice sends what waits for the device the caller's
// session claimed, and then what comes, for as long as the response is
// held open, the session claims the device and no newer stream of the
// device is opened.
func (s *Server) StreamMyRemoteDevice(w http.ResponseWriter, r *http.Request, path apigen.RemoteDeviceIdPath) {
	current, id, err := s.remoteAs(r, path)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	owner := current.user.GRN
	release, ok := s.remote.open.hold(owner)
	if !ok {
		writeError(w, errTooManyDeviceStreams)
		return
	}
	defer release()
	// Followed before anything is read, so that nothing is missed.
	changed, stop := s.remote.streams.Changes.Follow(owner)
	defer stop()
	name, err := s.remote.service.OpenStream(r.Context(), owner, id)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), presenceWriteTime)
		defer cancel()
		if err := s.remote.service.CloseStream(ctx, owner, id, name); err != nil {
			slog.WarnContext(ctx, "a device's stream was not noted as closed", slog.String("error", err.Error()))
		}
	}()
	out, err := openEventStream(w)
	if err != nil {
		return
	}
	d := &deviceStream{s: s, out: out, owner: owner, id: id, sent: map[device.Named]bool{},
		keys: map[remote.Hash]string{}, leavings: map[string]bool{}, present: map[remote.Hash]bool{}}
	if err := d.begin(r.Context()); err != nil {
		return
	}

	beat := time.NewTicker(s.remote.streams.Beat)
	defer beat.Stop()
	// The session is over at this moment whether anything says so or not.
	expired := time.NewTimer(time.Until(current.session.ExpiresAt))
	defer expired.Stop()
	for {
		beaten := false
		select {
		case <-r.Context().Done():
			return
		case <-s.remote.streams.Stopping:
			return
		case <-expired.C:
			return
		case <-changed:
		case <-beat.C:
			beaten = true
		}
		// What was allowed when the stream opened may not be now: the
		// device removed, or its session ended.
		if _, _, err := s.remoteAs(r, path); err != nil {
			return
		}
		mine, err := s.remote.service.BeatStream(r.Context(), owner, id, name)
		if err != nil || !mine {
			return
		}
		if beaten {
			if err := out.send(keepAliveComment); err != nil {
				return
			}
		}
		if err := d.follow(r.Context()); err != nil {
			return
		}
	}
}

// begin says the list, then all that waits, then that the device has it.
func (d *deviceStream) begin(ctx context.Context) error {
	head, err := d.s.remote.service.Head(ctx, d.owner)
	if err != nil {
		return err
	}
	if err := d.sayList(head); err != nil {
		return err
	}
	listed, err := d.s.remote.service.Devices(ctx, d.owner)
	if err != nil {
		return err
	}
	for _, one := range listed {
		d.keys[one.ID] = string(one.Keys.Signed.Document)
	}
	present, err := d.s.remote.service.Presences(ctx, d.owner)
	if err != nil {
		return err
	}
	for _, one := range present {
		d.present[one.Device] = one.Connected
	}
	if err := d.sayWaiting(ctx); err != nil {
		return err
	}
	kept, err := d.s.remote.service.KeptNumbers(ctx, d.owner, d.id)
	if err != nil {
		return err
	}
	ready := apigen.RemoteReady{Now: time.Now().UTC(), Kept: []apigen.RemoteKept{}}
	for _, one := range kept {
		ready.Kept = append(ready.Kept, apigen.RemoteKept{From: one.From.String(), Number: one.Number})
	}
	if err := d.out.event("ready", ready); err != nil {
		return err
	}
	return d.sayLeavings(ctx)
}

// follow says what changed since the last time.
func (d *deviceStream) follow(ctx context.Context) error {
	head, err := d.s.remote.service.Head(ctx, d.owner)
	if err != nil {
		return err
	}
	if head.Last != d.list {
		if err := d.sayList(head); err != nil {
			return err
		}
	}
	listed, err := d.s.remote.service.Devices(ctx, d.owner)
	if err != nil {
		return err
	}
	for _, one := range listed {
		document := string(one.Keys.Signed.Document)
		was, known := d.keys[one.ID]
		d.keys[one.ID] = document
		// The keys of a device added now come with its entry too.
		if !known || was != document {
			if err := d.out.event("keys", apigen.RemoteDeviceId{Device: one.ID.String()}); err != nil {
				return err
			}
		}
	}
	if err := d.sayWaiting(ctx); err != nil {
		return err
	}
	if err := d.sayLeavings(ctx); err != nil {
		return err
	}
	return d.sayPresences(ctx)
}

func (d *deviceStream) sayList(head device.Head) error {
	d.list = head.Last
	return d.out.event("list", apigen.RemoteList{
		Id: head.List.String(), Hash: head.Last.String(), Sequence: head.Sequence})
}

// sayWaiting writes each waiting envelope this stream has not written as
// it now is. A live one is deleted once written.
func (d *deviceStream) sayWaiting(ctx context.Context) error {
	waiting, err := d.s.remote.service.Names(ctx, d.owner, d.id)
	if err != nil {
		return err
	}
	now := make(map[device.Named]bool, len(waiting))
	var once []device.Taken
	for _, named := range waiting {
		if d.sent[named] {
			now[named] = true
			continue
		}
		envelope, held, err := d.s.remote.service.Read(ctx, d.owner, d.id, named.Place)
		if err != nil {
			return err
		}
		if !held {
			continue
		}
		head := base64.RawURLEncoding.EncodeToString(envelope.Head)
		signature := base64.RawURLEncoding.EncodeToString(envelope.Signature)
		if envelope.Ciphertext == nil {
			err = d.out.event("ended", apigen.RemoteEndedEnvelope{Head: head, Signature: signature})
		} else {
			err = d.out.event("envelope", apigen.RemoteEnvelope{Head: head, Signature: signature,
				Ciphertext: base64.RawURLEncoding.EncodeToString(envelope.Ciphertext)})
		}
		if err != nil {
			return err
		}
		now[named] = true
		if named.Class == remote.ClassLive {
			once = append(once, device.Taken{From: named.From, Class: named.Class, Number: named.Number,
				CiphertextHash: named.Body})
		}
	}
	d.sent = now
	if len(once) == 0 {
		return nil
	}
	return d.s.remote.service.Take(ctx, d.owner, d.id, once)
}

func (d *deviceStream) sayLeavings(ctx context.Context) error {
	released, err := d.s.remote.service.Leavings(ctx, d.owner)
	if err != nil {
		return err
	}
	for _, leaving := range released {
		if d.leavings[string(leaving.Document)] {
			continue
		}
		d.leavings[string(leaving.Document)] = true
		if err := d.out.event("leaving", signedToAPI(leaving)); err != nil {
			return err
		}
	}
	return nil
}

func (d *deviceStream) sayPresences(ctx context.Context) error {
	present, err := d.s.remote.service.Presences(ctx, d.owner)
	if err != nil {
		return err
	}
	for _, one := range present {
		if one.Device == d.id || d.present[one.Device] == one.Connected {
			continue
		}
		d.present[one.Device] = one.Connected
		if err := d.out.event("device", presenceToAPI(one)); err != nil {
			return err
		}
	}
	return nil
}

func presenceToAPI(p device.Presence) apigen.RemoteDevicePresence {
	out := apigen.RemoteDevicePresence{Device: p.Device.String(), Connected: p.Connected}
	if !p.Connected {
		heard := p.Heard.UTC()
		out.LastConnectedAt = &heard
	}
	return out
}
