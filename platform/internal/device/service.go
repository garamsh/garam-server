package device

import (
	"bytes"
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Service takes the documents of a person's devices and keeps those
// that keep the rules. The account a document names is the person's
// GRN.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService constructs a Service over store, which reads the time
// from now.
func NewService(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// BeginList begins owner's list with its first entry, in the place of
// the list whose last entry replaces names. session becomes that of the
// device the entry adds; an empty one claims nothing.
func (s *Service) BeginList(
	ctx context.Context, owner grn.GRN, first remote.Signed, replaces *remote.Hash, session string,
) error {
	list, err := remote.ReadList(owner.String(), []remote.Signed{first}, nil)
	if err != nil {
		return err
	}
	entry, err := added(owner, list, first, nil)
	if err != nil {
		return err
	}
	return s.store.Begin(ctx, owner, entry, replaces, session)
}

// Append adds an entry to owner's list, which adds or removes one
// device.
func (s *Service) Append(ctx context.Context, owner grn.GRN, id remote.Hash, signed remote.Signed) error {
	return s.store.Append(ctx, owner, id, func(entries []remote.Signed) (Entry, error) {
		list, err := remote.ReadList(owner.String(), entries, nil)
		if err != nil {
			return Entry{}, err
		}
		before := list.Devices()
		if err := list.Append(signed); err != nil {
			return Entry{}, err
		}
		return added(owner, list, signed, before)
	})
}

// PutKeyDocument keeps next as the key document of owner's device id,
// where it may take the place of the one held.
func (s *Service) PutKeyDocument(ctx context.Context, owner grn.GRN, id remote.Hash, next remote.Signed) error {
	return s.store.PutKeyDocument(ctx, owner, id,
		func(entries []remote.Signed, held KeyDocument) (KeyDocument, error) {
			list, err := remote.ReadList(owner.String(), entries, nil)
			if err != nil {
				return KeyDocument{}, err
			}
			listed, ok := list.Device(id)
			if !ok {
				return KeyDocument{}, ErrUnknownDevice
			}
			document, err := remote.NextKeyDocument(held.Signed, next, owner.String(), listed)
			if err != nil {
				return KeyDocument{}, err
			}
			return KeyDocument{Signed: next, Sequence: document.Sequence}, nil
		})
}

// added says what is kept of the entry list added last, where before are
// the devices it listed until then.
func added(owner grn.GRN, list *remote.List, signed remote.Signed, before []remote.Hash) (Entry, error) {
	hash, _ := list.Newest()
	entry := Entry{Signed: signed, Hash: hash}
	now := list.Devices()
	if len(now) < len(before) {
		for _, id := range before {
			if !slices.Contains(now, id) {
				entry.Removes = &id
			}
		}
		return entry, nil
	}
	id := now[len(now)-1]
	listed, _ := list.Device(id)
	if listed.Kind == remote.KindBrowser {
		return Entry{}, ErrBrowser
	}
	// A document that takes its own place is read and changes nothing.
	keys, err := remote.NextKeyDocument(listed.KeyDocument, listed.KeyDocument, owner.String(), listed)
	if err != nil {
		return Entry{}, err
	}
	entry.Adds = &Listed{
		Device: Device{ID: id, Kind: listed.Kind, Role: listed.Role, IdentityKey: listed.IdentityKey},
		Keys:   KeyDocument{Signed: listed.KeyDocument, Sequence: keys.Sequence},
	}
	// A passkey signs no entry and is read from the entry where it is
	// asked for.
	if key := listed.ApprovalKey; key != nil && key.Alg == remote.AlgorithmP256 {
		entry.Adds.ApprovalKey = key.Key
	}
	return entry, nil
}

// Head answers where owner's list stands, or ErrNoList.
func (s *Service) Head(ctx context.Context, owner grn.GRN) (Head, error) {
	return s.store.Head(ctx, owner)
}

// Entries answers up to most of the entries of owner's list after the
// sequence after, the first one first.
func (s *Service) Entries(
	ctx context.Context, owner grn.GRN, list remote.Hash, after int64, most int32,
) ([]remote.Signed, error) {
	return s.store.Entries(ctx, owner, list, after, most)
}

// Devices answers owner's listed devices, in the order they were added.
func (s *Service) Devices(ctx context.Context, owner grn.GRN) ([]Listed, error) {
	return s.store.Devices(ctx, owner)
}

// SessionDevice answers the device the session claimed. It is the one
// device a request of that session may act as: an ID a caller sends is
// compared with it and never taken in its place.
func (s *Service) SessionDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, error) {
	return s.store.SessionDevice(ctx, owner, session)
}

// ClaimedDevice answers the device the session claimed, and false where
// it claimed none. It says what a session may still claim, and lets it
// act as nothing: that is SessionDevice.
func (s *Service) ClaimedDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, bool, error) {
	return s.store.ClaimedDevice(ctx, owner, session)
}

// ListedDevice answers owner's listed device id.
func (s *Service) ListedDevice(ctx context.Context, owner grn.GRN, id remote.Hash) (Device, error) {
	return s.store.ListedDevice(ctx, owner, id)
}

// IsLast reports whether signed is the last entry of owner's list id.
func (s *Service) IsLast(ctx context.Context, owner grn.GRN, id remote.Hash, signed remote.Signed) (bool, error) {
	head, err := s.store.Head(ctx, owner)
	if err != nil || head.List != id {
		return false, err
	}
	last, err := s.store.Entries(ctx, owner, id, head.Sequence-1, 1)
	if err != nil || len(last) == 0 {
		return false, err
	}
	return bytes.Equal(last[0].Document, signed.Document) && bytes.Equal(last[0].Signature, signed.Signature), nil
}
