package document

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A file of a page is sent in parts, each sealed and kept as one object
// of a store beside the database (ADR-0385, garam's ADR-0387).

const (
	// UploadLasts is how long after its last part an upload lapses.
	UploadLasts = 24 * time.Hour
	// MaxUploads is how many uploads a person or a bot has open at once
	// in an organization.
	MaxUploads = 20
	// reservedShare is the part of an organization's room that the
	// unfinished uploads of one person or bot reserve at most: 1 over it.
	reservedShare = 4
	// MaxPiecesHeld is how many pieces a process holds in memory at once
	// of each Way, of which one organization holds half at most.
	MaxPiecesHeld = 16
	// MaxPiecesOfCaller is how many of them one person or bot holds.
	MaxPiecesOfCaller = 4
	// retryHeld is how soon a caller past one of these tries again.
	retryHeld = 2 * time.Second
)

// ReasonFilesUnavailable is the code of a store that does not answer,
// or that this process has no settings of while files are in one.
const ReasonFilesUnavailable = "cowork.files_unavailable"

// Sentinel errors.
var (
	ErrFilesUnconfigured = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.files_unconfigured",
		"this garam has no store for files", nil)
	ErrFilesUnavailable = errorx.NewWithReason(errorx.KindUnavailable, errorx.Reason{Code: ReasonFilesUnavailable},
		"the store of files does not answer")
	ErrUploadUnknown    = errorx.NewWithCode(errorx.KindNotFound, "cowork.upload_unknown", "no such upload", nil)
	ErrUploadIncomplete = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.upload_incomplete",
		"a part of the file was not sent", nil)
	// ErrUploadTarget is a draft naming no one place for its file.
	ErrUploadTarget = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.upload_target",
		"an upload names a page and its version, or the page a new one goes under", nil)
	ErrUploadSize = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.upload_size", "a file's size is not negative", nil)
	ErrUploads    = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.uploads",
		fmt.Sprintf("a person or a bot has at most %d uploads open at once in an organization", MaxUploads),
		map[string]string{"max": strconv.Itoa(MaxUploads)})
	// ErrUploadsRoom is one person or bot reserving past their share.
	ErrUploadsRoom = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.uploads_room",
		"your unfinished uploads reserve as much of the organization's room as one may", nil)
	errPartUnderWay = errorx.NewWithCode(errorx.KindAborted, "cowork.upload_part_busy", "the part is being sent already", nil)
	errPiecesHeld   = errorx.New(errorx.KindUnavailable, "as many parts of files are under way as this process takes")
	// ErrPiecesShare is a caller, or their organization, holding its
	// share of those a process takes.
	ErrPiecesShare = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.pieces_held",
		"as many parts of files are under way for you or your organization as are taken at once", nil)
)

// RetryError is a refusal that passes, with when to try again.
type RetryError struct {
	coded
	After time.Duration
}

// Unwrap answers the refusal.
func (e *RetryError) Unwrap() error { return e.coded }

// PartUnderWay refuses a part that another call is storing, or may
// still be, for that long.
func PartUnderWay(left time.Duration) error { return &RetryError{errPartUnderWay, left} }

// coded is a refusal with its code, embedded under a name that leaves
// Error a method.
type coded = errorx.Error

// FileSizeError is a file past the most one holds.
type FileSizeError struct {
	coded
	Limit int64
}

// Unwrap answers the coded refusal.
func (e *FileSizeError) Unwrap() error { return e.coded }

// TooLarge refuses a file of more than limit bytes.
func TooLarge(limit int64) error {
	return &FileSizeError{Limit: limit, coded: errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.file_size",
		fmt.Sprintf("a file is at most %d bytes", limit), map[string]string{"bytes": strconv.FormatInt(limit, 10)})}
}

// FilesFullError is an upload the organization's files have no room
// for.
type FilesFullError struct {
	coded
	Usage FilesUsage
}

// Unwrap answers the coded refusal.
func (e *FilesFullError) Unwrap() error { return e.coded }

// FilesFull refuses an upload that u leaves no room for.
func FilesFull(u FilesUsage) error {
	return &FilesFullError{Usage: u, coded: errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.files_full",
		"the organization's files have no room for this one", nil)}
}

// FilesUsage is what an organization's files take, in bytes.
type FilesUsage struct {
	// Available is whether this garam has a store for files.
	Available bool
	// Used is of the files of pages, of versions and of the trash,
	// Reserved of uploads not finished, each at its whole size, and
	// Returning of what is deleted and not yet gone from the store.
	Used, Reserved, Returning int64
	// ReturnsAt is when the first of Returning comes back, nil where
	// there is none.
	ReturnsAt *time.Time
	// Limit is the most all of them take, and FileLimit the most one
	// file holds.
	Limit, FileLimit int64
}

// Left is what a new file may take.
func (u FilesUsage) Left() int64 { return max(0, u.Limit-u.Used-u.Reserved-u.Returning) }

// MayReserve refuses size more bytes to a caller whose unfinished
// uploads reserve reserved of limit. One file alone may be past the
// share.
func MayReserve(reserved, size, limit int64) error {
	if reserved > 0 && size > limit/reservedShare-reserved {
		return ErrUploadsRoom
	}
	return nil
}

// UploadDraft is a file about to be sent: over the file of the page
// Page as it stood at Version, or as a new page under Parent, or
// at the top where that is empty.
type UploadDraft struct {
	Name    string
	Size    int64
	Parent  string
	Page    string
	Version int
}

// Check answers the draft with its name as it is kept.
func (d UploadDraft) Check() (UploadDraft, error) {
	name, err := Title(d.Name)
	if err != nil || name == "" {
		return UploadDraft{}, cowork.ErrTitle
	}
	d.Name = name
	switch {
	case d.Size < 0:
		return UploadDraft{}, ErrUploadSize
	case d.Page == "" && d.Version != 0, d.Page != "" && d.Parent != "":
		return UploadDraft{}, ErrUploadTarget
	case d.Page != "" && d.Version < 1:
		return UploadDraft{}, ErrVersion
	}
	return d, nil
}

// Upload is a file being sent, or one sent.
type Upload struct {
	ID   string
	Size int64
	// Page is the page whose file it is, or will be. Until a new page is
	// made, New is set and it goes under Parent.
	Page   string
	New    bool
	Parent string
	// Parts are the numbers of those kept, in order.
	Parts     []int
	ExpiresAt time.Time
}

// File is one file of a page, read by range. Its bytes do not change.
type File struct {
	// Name is what it is saved as: its own, or its page's title where it
	// was kept without one.
	Name      string
	MediaType string
	Size      int64
	// Tag is another for other bytes.
	Tag string
	// Outside is whether outside words are in its page.
	Outside bool
	// Read yields the bytes from from to to, both counted in, piece
	// after piece, and none where from is not under Size. An error is the
	// last thing it yields.
	Read func(ctx context.Context, from, to int64) iter.Seq2[[]byte, error]
}

// FileStore keeps the files of pages. An upload is reached by who
// started it alone, and is ErrUploadUnknown to anyone else and once it
// lapsed.
type FileStore interface {
	StartUpload(ctx context.Context, org grn.GRN, by string, d UploadDraft) (Upload, error)
	Upload(ctx context.Context, org grn.GRN, by, id string) (Upload, error)
	// PutUploadPart keeps one part, in the place of what was sent as it
	// before. It goes on to its end where ctx is canceled, so a sender
	// that leaves loses no part it had sent.
	PutUploadPart(ctx context.Context, org grn.GRN, by, id string, part int, data []byte) error
	// FinishUpload makes the page or its version once every part is
	// kept, and answers the page again where it did before.
	FinishUpload(ctx context.Context, org grn.GRN, by, id string) (Node, error)
	CancelUpload(ctx context.Context, org grn.GRN, by, id string) error
	// CancelAnyUpload gives up an upload whoever started it, for those
	// who manage the organization.
	CancelAnyUpload(ctx context.Context, org grn.GRN, id string) error
	// PutFile sends a whole file of at most MaxFileBytes over a version
	// of a page, 0 for the latest. It is named by the page's title.
	PutFile(ctx context.Context, org grn.GRN, editor, id string, version int, data []byte) (Node, error)
	// File answers the file the page id had at a version, 0 for the
	// latest; a page of a bot's memory only where reach is its home. A
	// version that recorded no file answers ErrNoFile.
	File(ctx context.Context, org grn.GRN, id, reach string, version int) (File, error)
	FilesUsage(ctx context.Context, org grn.GRN) (FilesUsage, error)
	// HoldPiece takes one of the places a process has for a piece of by
	// in memory, which release gives back, or refuses with a RetryError.
	// owner is who answers for by: a bot's owner, and by itself for a
	// person.
	HoldPiece(way Way, org grn.GRN, by, owner string) (release func(), err error)
}

// Way is which way a piece goes. Each has places of its own, so those
// taking files do not stop those sending them.
type Way int

// The ways of a piece.
const (
	Sending Way = iota
	Receiving
)

// Holder bounds the pieces a process holds in memory.
type Holder struct {
	mu   sync.Mutex
	all  int
	ways [2]places
}

// places are those of one Way that are taken.
type places struct {
	all             int
	orgs, ofCallers map[string]int
}

// NewHolder constructs a Holder of n places each way.
func NewHolder(n int) *Holder {
	h := &Holder{all: n}
	for i := range h.ways {
		h.ways[i] = places{orgs: map[string]int{}, ofCallers: map[string]int{}}
	}
	return h
}

// Hold implements FileStore's HoldPiece. A caller and its owner have a
// share each in every organization together, so neither a person in
// several nor their bots take more than one.
func (h *Holder) Hold(way Way, org grn.GRN, by, owner string) (release func(), err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, o := &h.ways[way], org.String()
	callers := []string{by}
	if owner != by {
		callers = append(callers, owner)
	}
	full := func(caller string) bool { return p.ofCallers[caller] >= MaxPiecesOfCaller }
	switch {
	case slices.ContainsFunc(callers, full) || p.orgs[o] >= max(1, h.all/2):
		return nil, &RetryError{ErrPiecesShare, retryHeld}
	case p.all >= h.all:
		return nil, &RetryError{errPiecesHeld, retryHeld}
	}
	p.all++
	p.orgs[o]++
	for _, caller := range callers {
		p.ofCallers[caller]++
	}
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		p.all--
		give(p.orgs, o)
		for _, caller := range callers {
			give(p.ofCallers, caller)
		}
	}, nil
}

// give gives one of key's places back, and forgets a key with none.
func give(taken map[string]int, key string) {
	if taken[key]--; taken[key] == 0 {
		delete(taken, key)
	}
}

// FileTitle is the title a page takes with a file named name in the
// place of the file cur has: name, where the title is that file's name,
// and its own otherwise.
func FileTitle(cur Node, name string) string {
	if name != "" && cur.File != nil && cur.File.Name != "" && cur.File.Name == cur.Title {
		return name
	}
	return cur.Title
}
