package device

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Store keeps people's lists of devices. It judges no document: what
// writes one is given to it as a function, which it runs with the list
// held, so that no other write of it happens meanwhile.
type Store interface {
	// Begin keeps first as a new list of owner's. replaces names the last
	// entry of the list it takes the place of, and is nil where owner has
	// none. Anything else, the present list's own first entry included, is
	// ErrListMoved. session, where one is given, becomes that of the
	// first device.
	Begin(ctx context.Context, owner grn.GRN, first Entry, replaces *remote.Hash, session string) error
	// Append adds to owner's list the entry judge makes of the entries
	// the list has, the first one first.
	Append(ctx context.Context, owner grn.GRN, list remote.Hash,
		judge func(entries []remote.Signed) (Entry, error)) error
	// PutKeyDocument keeps what judge makes of the list's entries and the
	// key document held of the listed device id.
	PutKeyDocument(ctx context.Context, owner grn.GRN, id remote.Hash,
		judge func(entries []remote.Signed, held KeyDocument) (KeyDocument, error)) error
	// BeginApproval opens owner's approval under id, which ends 2 minutes
	// from now, in the place of the one before. One open under the same ID
	// is answered as it is.
	BeginApproval(
		ctx context.Context, owner grn.GRN, id remote.RandomID, way remote.Way, adds remote.Kind, asker string,
	) (Approval, error)
	// OpenApproval answers owner's approval that has not ended, or
	// ErrNoApproval.
	OpenApproval(ctx context.Context, owner grn.GRN) (Approval, error)
	EndApproval(ctx context.Context, owner grn.GRN, id remote.RandomID) error
	// GivePart keeps what judge makes of owner's open approval id, with
	// the approval held. One that is not open is ErrApprovalOver.
	GivePart(ctx context.Context, owner grn.GRN, id remote.RandomID,
		judge func(held Approval) (Approval, error)) (Approval, error)
	// PutLeaving keeps the leaving judge makes of the list's entries as
	// that of the listed device id. A released one is handed to the other
	// devices and ends what waits for the browser, and stays released.
	// A session that is named has to be that of id still, else it is
	// ErrOtherDevice.
	PutLeaving(ctx context.Context, owner grn.GRN, session string, id remote.Hash, released bool,
		judge func(entries []remote.Signed) (remote.Signed, error)) error
	// ClaimDevice makes session that of the device judge answers, of the
	// list's entries and released leavings. A session that is not
	// owner's is remote.ErrClaim, and one that claimed another device is
	// ErrOtherDevice.
	ClaimDevice(ctx context.Context, owner grn.GRN, session string,
		judge func(entries, leavings []remote.Signed) (remote.Hash, error)) (remote.Hash, error)
	// ListedDevice answers owner's listed device id, or ErrUnknownDevice.
	ListedDevice(ctx context.Context, owner grn.GRN, id remote.Hash) (Device, error)
	// Leavings answers the released leavings of owner's listed devices.
	Leavings(ctx context.Context, owner grn.GRN) ([]remote.Signed, error)
	// PutEnvelope keeps sealed where judge takes it. Both its devices are
	// listed and did not leave, else it is ErrUnknownDevice. A session
	// that is named has to be that of the sender still, else it is
	// ErrOtherDevice.
	PutEnvelope(ctx context.Context, owner grn.GRN, session string, sealed Sealed, judge func(Box) error) error
	// PutReader keeps hash as that of the one reader token of the phone
	// id, which session claimed, and answers when it ends.
	PutReader(
		ctx context.Context, owner grn.GRN, session string, id remote.Hash, hash string, lasts time.Duration,
	) (time.Time, error)
	// CountRead counts one read with the token of hash and answers whose
	// phone it is and how many reads of this minute it is, which is at
	// most one past most. A token that reads nothing is ErrReaderOver.
	CountRead(ctx context.Context, hash string, most int32) (Reader, error)
	// Woken answers at most most of what waits for owner's device id
	// that it was to be woken for, the newest first.
	Woken(ctx context.Context, owner grn.GRN, id remote.Hash, most int32) ([]remote.Envelope, error)
	Waiting(ctx context.Context, owner grn.GRN, id remote.Hash, after Place, most int32) ([]Waiting, error)
	// Take deletes each named envelope waiting for id whose held head
	// match takes for it.
	Take(ctx context.Context, owner grn.GRN, id remote.Hash, taken []Taken,
		match func(head remote.Bytes, named Taken) bool) error
	// PutPush keeps to as where the listed phone id, which did not leave
	// and which session claimed, is woken.
	PutPush(ctx context.Context, owner grn.GRN, session string, id remote.Hash, to PushToken) error
	// DeletePush forgets it, where session is that of id.
	DeletePush(ctx context.Context, owner grn.GRN, session string, id remote.Hash) error
	// ClaimPush takes one push of the phone to for the host from, false
	// where it is not to be woken now.
	ClaimPush(ctx context.Context, owner grn.GRN, from, to remote.Hash, platforms []Platform,
		apart time.Duration, mostADay int32) (PushToken, bool, error)
	// PushWait is how long until apart has passed since the last push of
	// the phone, and nothing where it has or no token is held.
	PushWait(ctx context.Context, owner grn.GRN, id remote.Hash, apart time.Duration) (time.Duration, error)
	// StillWaits is whether an envelope one of from sent waits for to.
	StillWaits(ctx context.Context, owner grn.GRN, from []remote.Hash, to remote.Hash) (bool, error)
	// ForgetPush empties the token of that registration and no later one.
	ForgetPush(ctx context.Context, owner grn.GRN, id remote.Hash, registration string) error
	Sweep(ctx context.Context) error
	// Head answers where owner's list stands, or ErrNoList.
	Head(ctx context.Context, owner grn.GRN) (Head, error)
	// Entries answers up to most of the entries of owner's list after the
	// sequence after. A list that is not the present one is ErrOtherList.
	Entries(ctx context.Context, owner grn.GRN, list remote.Hash, after int64, most int32) ([]remote.Signed, error)
	// Devices answers owner's listed devices, in the order they were
	// added.
	Devices(ctx context.Context, owner grn.GRN) ([]Listed, error)
	// ClaimedDevice answers the device the session claimed, listed still
	// or not, and false where it claimed none.
	ClaimedDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, bool, error)
	// SessionDevice answers the device of owner's that session claimed
	// and that is listed and did not leave, or ErrOtherDevice.
	SessionDevice(ctx context.Context, owner grn.GRN, session string) (remote.Hash, error)
	// OpenStream makes a new stream the one of owner's device id.
	OpenStream(ctx context.Context, owner grn.GRN, id remote.Hash) (string, error)
	// BeatStream notes that the stream is heard of, and reports false
	// where it is no longer its device's.
	BeatStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) (bool, error)
	// CloseStream ends the stream, where it is still its device's.
	CloseStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) error
	// OpenAskStream makes a new stream for requests the one of session.
	OpenAskStream(ctx context.Context, owner grn.GRN, session string) (string, error)
	// BeatAskStream notes that it is heard of, and reports false where it
	// is no longer its session's.
	BeatAskStream(ctx context.Context, owner grn.GRN, session, stream string) (bool, error)
	// CloseAskStream ends it, where it is still its session's.
	CloseAskStream(ctx context.Context, owner grn.GRN, session, stream string) error
	// AskStreams answers those that are open and were heard of lately.
	AskStreams(ctx context.Context, owner grn.GRN) ([]Askable, error)
	// CountAsk counts one request of target, and answers false where most
	// were counted within the hour.
	CountAsk(ctx context.Context, owner grn.GRN, target string, most int32) (bool, error)
	// NotifyAsk tells every process of note, and keeps nothing of it.
	NotifyAsk(ctx context.Context, note AskNote) error
	// Presences answers each device that ever opened a stream.
	Presences(ctx context.Context, owner grn.GRN) ([]Presence, error)
	// KeptNumbers answers the last kept number of each listed sender.
	KeptNumbers(ctx context.Context, owner grn.GRN, id remote.Hash) ([]Kept, error)
	// Names answers what waits for id, without the bytes.
	Names(ctx context.Context, owner grn.GRN, id remote.Hash) ([]Named, error)
	// Read answers one envelope that waits for id.
	Read(ctx context.Context, owner grn.GRN, id remote.Hash, at Place) (remote.Envelope, bool, error)
}
