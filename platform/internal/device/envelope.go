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

// How much may wait: kept envelopes for one host, and the bytes of an
// account's kept envelopes.
const (
	maxKeptForHost = 200
	maxKeptBytes   = 32 << 20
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
}

// Waiting is what waits for a device. A kept envelope that ended has no
// ciphertext.
type Waiting struct {
	remote.Envelope
	Class remote.Class
}

// Taken names an envelope its recipient took.
type Taken struct {
	From           remote.Hash
	Class          remote.Class
	Number         int64
	CiphertextHash remote.Hash
}

// Box is what an envelope is judged against: its two devices, and what
// is kept waiting besides it.
type Box struct {
	Sender, Recipient Device
	KeptForRecipient  int64
	KeptBytes         int64
}

// Send keeps an envelope of owner's device from until its recipient
// takes it or it ends. Nothing of an envelope is put into an error.
func (s *Service) Send(ctx context.Context, owner grn.GRN, from remote.Hash, envelope remote.Envelope) error {
	if len(envelope.Head) > maxDocument || len(envelope.Signature) != signatureBytes {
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
	sealed := Sealed{Envelope: envelope, From: head.From, To: head.To, Class: head.Class, Number: head.Number}
	if head.Until != 0 {
		ends := time.UnixMilli(head.Until)
		sealed.Ends = &ends
	}
	return s.store.PutEnvelope(ctx, owner, sealed, func(box Box) error {
		sender := remote.Device{IdentityKey: box.Sender.IdentityKey}
		if err := envelope.CheckSignature(sender); err != nil {
			return err
		}
		if sealed.Class != remote.ClassKept {
			return nil
		}
		if box.Recipient.Role.Hosts() && box.KeptForRecipient >= maxKeptForHost ||
			box.KeptBytes+int64(len(envelope.Ciphertext)) > maxKeptBytes {
			return ErrBoxFull
		}
		return nil
	})
}

// Waiting answers what waits for owner's device id.
func (s *Service) Waiting(ctx context.Context, owner grn.GRN, id remote.Hash) ([]Waiting, error) {
	return s.store.Waiting(ctx, owner, id)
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
