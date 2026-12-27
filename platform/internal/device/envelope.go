package device

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How much may wait. An envelope of the class latest is one for a
// sender and a recipient and needs no bound.
const (
	// Kept ones: so many for each recipient, and so many bytes for all the
	// hosts of an account and, apart from them, all its viewers.
	maxKeptForHost   = 200
	maxKeptForViewer = 1000
	maxKeptBytes     = 32 << 20
	// Live ones: so many for a sender and a recipient, and so many bytes
	// for an account.
	maxLivePerPair = 256
	maxLiveBytes   = 32 << 20
	// The heads of kept ones that ended are held for 30 days: so many
	// bytes of them of one sender, and so many in an account, past either
	// of which no kept one is taken. So one device fills no account.
	maxEndedHeadBytesOfADevice = 32 << 20
	maxEndedHeadBytes          = 128 << 20
)

// ErrBoxFull refuses a kept envelope for which there is no room. It
// stays with its sender.
var ErrBoxFull = errorx.NewWithReason(errorx.KindAlreadyExists,
	errorx.Reason{Code: "remote.box_full"}, "too much is waiting already")

// Sealed is an envelope with what its head says of where it goes.
type Sealed struct {
	remote.Envelope
	From, To remote.Hash
	Class    remote.Class
	Number   int64
	// Ends is nil for one without an end.
	Ends *time.Time
	// Ended is one whose end has passed as it is sent.
	Ended bool
	// Wake is that its sender asked for the recipient to be woken.
	Wake bool
}

// Place is where an envelope stands in what waits for a device. The
// zero one is before all of them.
type Place struct {
	From   remote.Hash
	Class  remote.Class
	Number int64
}

// Waiting is what waits for a device. A kept envelope that ended has no
// ciphertext.
type Waiting struct {
	remote.Envelope
	Place
}

// waitingPage is how many envelopes are read at once.
const waitingPage = 200

// Taken names an envelope its recipient took.
type Taken struct {
	From           remote.Hash
	Class          remote.Class
	Number         int64
	CiphertextHash remote.Hash
}

// Box is what an envelope is judged against: its two devices, and what
// waits besides it that its class is bounded by.
type Box struct {
	Sender, Recipient Device
	// Count is the envelopes of its class that wait for its recipient,
	// from its sender alone where it is a live one.
	Count int64
	// Bytes is the ciphertext of its class that waits in the account, of
	// a kept one for the hosts or for the viewers as its recipient is.
	Bytes int64
	// EndedHeads is the bytes of the heads held in the account of kept
	// ones that ended, and SenderEndedHeads those of them that are the
	// sender's. They are counted for a kept one alone.
	EndedHeads, SenderEndedHeads int64
}

// Wakes is that an envelope in b may ask to wake its recipient, as a
// host's to a phone alone may.
func (b Box) Wakes() bool {
	return b.Sender.Role.Hosts() && b.Recipient.Kind == remote.KindPhone
}

// room is ErrBoxFull where an envelope of that class and size does not
// fit into b.
func (b Box) room(class remote.Class, size int) error {
	most, mostBytes := int64(0), int64(0)
	switch class {
	case remote.ClassLatest:
		return nil
	case remote.ClassLive:
		most, mostBytes = maxLivePerPair, maxLiveBytes
	default:
		most, mostBytes = maxKeptForViewer, maxKeptBytes
		if b.Recipient.Role.Hosts() {
			most = maxKeptForHost
		}
	}
	if b.Count >= most || b.Bytes+int64(size) > mostBytes {
		return ErrBoxFull
	}
	return nil
}

// Send keeps an envelope of owner's device from until its recipient
// takes it or it ends. wake notes that the recipient is to be woken for
// it. Nothing of an envelope is put into an error.
func (s *Service) Send(
	ctx context.Context, owner grn.GRN, session string, from remote.Hash, envelope remote.Envelope, wake bool,
) error {
	if len(envelope.Signature) != signatureBytes {
		return remote.ErrSize
	}
	head, err := remote.ReadHead(envelope)
	if err != nil {
		return err
	}
	switch {
	case head.Account != owner.String():
		return remote.ErrAccount
	case head.From != from:
		return remote.ErrSender
	case *head.CiphertextHash != remote.Hash(sha256.Sum256(envelope.Ciphertext)):
		return remote.ErrCiphertext
	}
	if err := head.CheckTimes(s.now().UnixMilli()); err != nil {
		return err
	}
	sealed := Sealed{Envelope: envelope, From: head.From, To: head.To, Class: head.Class, Number: head.Number,
		Wake: wake}
	if head.Until != 0 {
		ends := time.UnixMilli(head.Until)
		sealed.Ends, sealed.Ended = &ends, !ends.After(s.now())
	}
	return s.store.PutEnvelope(ctx, owner, session, sealed, func(box Box) error {
		sender := remote.Device{IdentityKey: box.Sender.IdentityKey}
		if err := envelope.CheckSignature(sender); err != nil {
			return err
		}
		// An ended one leaves its head too, so this is asked first.
		if box.SenderEndedHeads > maxEndedHeadBytesOfADevice || box.EndedHeads > maxEndedHeadBytes {
			return ErrBoxFull
		}
		// No ciphertext of an ended one is kept, so it takes no room.
		if sealed.Ended {
			return nil
		}
		return box.room(sealed.Class, len(envelope.Ciphertext))
	})
}

// Waiting answers a page of what waits for owner's device id, from
// after a place on, and the place the next one begins after, which is
// nil where this is the last.
func (s *Service) Waiting(
	ctx context.Context, owner grn.GRN, id remote.Hash, after Place,
) ([]Waiting, *Place, error) {
	found, err := s.store.Waiting(ctx, owner, id, after, waitingPage)
	if err != nil || len(found) < waitingPage {
		return found, nil, err
	}
	return found, &found[len(found)-1].Place, nil
}

// Take deletes the envelopes owner's device id says it took. One that
// was replaced since it was sent to the device stays.
func (s *Service) Take(ctx context.Context, owner grn.GRN, id remote.Hash, taken []Taken) error {
	return s.store.Take(ctx, owner, id, taken, func(held remote.Bytes, named Taken) bool {
		var head remote.Head
		return json.Unmarshal(held, &head) == nil && head.CiphertextHash != nil &&
			*head.CiphertextHash == named.CiphertextHash
	})
}

// Sweep deletes what has ended: envelopes and approvals, and of a kept
// envelope its body, whose head stays for 30 days.
func (s *Service) Sweep(ctx context.Context) error { return s.store.Sweep(ctx) }
