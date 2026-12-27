// Package device holds what garam keeps of a person's own devices: the
// list they sign of each other, their key documents and what they seal
// for each other (ADR-0447). garam reads what it has to of a document
// and keeps the bytes that were signed. The documents and the list's
// rules are lib/remote's.
package device

import (
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/remote"
)

// The sizes of a signed document and of its signature.
const (
	maxDocument    = 16384
	signatureBytes = 64
)

// Head is where a person's list stands.
type Head struct {
	List     remote.Hash
	Sequence int64
	Last     remote.Hash
}

// Device is what is kept of a listed device beside the entries.
type Device struct {
	ID          remote.Hash
	Kind        remote.Kind
	Role        remote.Role
	IdentityKey []byte
	// ApprovalKey signs entries. A browser may have none.
	ApprovalKey []byte
}

// KeyDocument is a device's key document.
type KeyDocument struct {
	remote.Signed
	Sequence int64
}

// Listed is a listed device with its newest key document.
type Listed struct {
	Device
	Keys KeyDocument
}

// Entry is an entry that was found to keep the list's rules, with what
// is kept of it. It adds a device or removes one.
type Entry struct {
	remote.Signed
	Hash    remote.Hash
	Adds    *Listed
	Removes *remote.Hash
}

// Refusals of the list.
var (
	ErrNoList = errorx.NewWithReason(errorx.KindNotFound,
		errorx.Reason{Code: "remote.no_list"}, "no list of devices was begun")
	ErrOtherList = errorx.NewWithReason(errorx.KindNotFound,
		errorx.Reason{Code: "remote.other_list"}, "that list is not the account's present one")
	ErrListMoved = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.list_moved"}, "the list of devices has moved on")
	ErrNotAnApps = errorx.New(errorx.KindPermissionDenied,
		"only an app signed in on a computer or a phone does this")
	ErrNotTheChats = errorx.New(errorx.KindPermissionDenied,
		"a browser's device is claimed from the chat's origin alone")
	ErrUnknownDevice = errorx.NewWithReason(errorx.KindNotFound,
		errorx.Reason{Code: "remote.unlisted"}, "that device is not listed")
	ErrOtherDevice = errorx.NewWithReason(errorx.KindPermissionDenied,
		errorx.Reason{Code: "remote.other_device"}, "this session is not that device")
)
