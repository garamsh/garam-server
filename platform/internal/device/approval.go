package device

import (
	"bytes"
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Part names one of the things the two devices of an approval give each
// other.
type Part string

// The parts.
const (
	PartCommitment  Part = "commitment"
	PartListedOffer Part = "listed-offer"
	PartNewOffer    Part = "new-offer"
	PartProof       Part = "proof"
)

// Approval is a person's open approval with the parts given so far. A
// part that was not given yet is nil.
type Approval struct {
	ID  remote.RandomID
	Way remote.Way
	// Adds is the kind of device the listed one said it is adding, or
	// empty where it said none. Nothing is decided by it: the proof and
	// the signatures are what the two devices check.
	Adds remote.Kind
	// For is the session whose request the approval answers, or empty.
	// Where it is set, the new device's parts are taken from it alone.
	For         string
	Ends        time.Time
	Commitment  []byte
	ListedOffer *remote.Signed
	NewOffer    *remote.Signed
	Proof       []byte
}

// PartValue is what one part holds: an offer has Offer, and the
// commitment and the proof have Value.
type PartValue struct {
	Offer *remote.Signed
	Value []byte
}

// Refusals of an approval.
var (
	ErrNoApproval = errorx.NewWithReason(errorx.KindNotFound,
		errorx.Reason{Code: "remote.no_approval"}, "no approval is open")
	ErrApprovalOver = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.approval_over"}, "that approval is over")
	ErrPartGiven = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.part_given"}, "that part was given with other bytes")
	ErrPartOrder = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.part_order"}, "that part is given after another")
	ErrPartForm = errorx.New(errorx.KindInvalidArgument, "that is not a part of an approval")
	ErrWay      = errorx.New(errorx.KindInvalidArgument, "an approval is by a QR code or by numbers")
	ErrAdds     = errorx.New(errorx.KindInvalidArgument, "an approval adds a phone or a PC")
)

// BeginApproval opens owner's approval under id. The one that was open
// before is over. Begun again as it is open, it is answered with its
// parts, and by another way, for another kind or for another session it
// is ErrPartGiven. asker is the session whose request it answers, or
// empty.
func (s *Service) BeginApproval(
	ctx context.Context, owner grn.GRN, id remote.RandomID, way remote.Way, adds remote.Kind, asker string,
) (Approval, error) {
	if way != remote.WayQR && way != remote.WayNumbers {
		return Approval{}, ErrWay
	}
	switch adds {
	case "", remote.KindPhone, remote.KindPC:
	case remote.KindBrowser:
		return Approval{}, ErrBrowser
	default:
		return Approval{}, ErrAdds
	}
	begun, err := s.store.BeginApproval(ctx, owner, id, way, adds, asker)
	if err == nil && (begun.Way != way || begun.Adds != adds || begun.For != asker) {
		return Approval{}, ErrPartGiven
	}
	return begun, err
}

// OpenApproval answers owner's open approval, or ErrNoApproval.
func (s *Service) OpenApproval(ctx context.Context, owner grn.GRN) (Approval, error) {
	return s.store.OpenApproval(ctx, owner)
}

// EndApproval ends owner's approval id, which may be over already.
func (s *Service) EndApproval(ctx context.Context, owner grn.GRN, id remote.RandomID) error {
	return s.store.EndApproval(ctx, owner, id)
}

// GivePart keeps value as the part of owner's approval id and answers
// the approval. What an offer says is checked by the two devices alone.
// A part of the new device's, of an approval for a session, is taken from
// that session alone.
func (s *Service) GivePart(
	ctx context.Context, owner grn.GRN, id remote.RandomID, part Part, value PartValue, session string,
) (Approval, error) {
	return s.store.GivePart(ctx, owner, id, func(held Approval) (Approval, error) {
		if held.For != "" && part != PartListedOffer && held.For != session {
			return held, ErrOtherDevice
		}
		return held.with(part, value)
	})
}

// with is the approval once part was given value. A part is written
// once: the same bytes again change nothing and others are
// ErrPartGiven.
func (a Approval) with(part Part, value PartValue) (Approval, error) {
	switch part {
	case PartCommitment:
		err := once(&a.Commitment, value)
		return a, err
	case PartProof:
		err := once(&a.Proof, value)
		return a, err
	case PartListedOffer:
		if a.Way == remote.WayNumbers && a.Commitment == nil {
			return a, ErrPartOrder
		}
		err := onceOffer(&a.ListedOffer, value)
		return a, err
	case PartNewOffer:
		if a.Way == remote.WayNumbers && a.ListedOffer == nil {
			return a, ErrPartOrder
		}
		err := onceOffer(&a.NewOffer, value)
		return a, err
	}
	return a, ErrPartForm
}

func once(held *[]byte, value PartValue) error {
	switch {
	case value.Offer != nil || len(value.Value) != len(remote.Hash{}):
		return ErrPartForm
	case *held == nil:
		*held = value.Value
	case !bytes.Equal(*held, value.Value):
		return ErrPartGiven
	}
	return nil
}

func onceOffer(held **remote.Signed, value PartValue) error {
	offer := value.Offer
	switch {
	case offer == nil || value.Value != nil ||
		len(offer.Document) == 0 || len(offer.Document) > maxDocument || len(offer.Signature) != signatureBytes:
		return ErrPartForm
	case *held == nil:
		*held = offer
	case !bytes.Equal((*held).Document, offer.Document) || !bytes.Equal((*held).Signature, offer.Signature):
		return ErrPartGiven
	}
	return nil
}
