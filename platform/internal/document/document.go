// Package document owns the documents of an organization: a title, a
// description and content in md, html, txt or canvas, kept in folders
// and edited by its members (ADR-0277).
//
// The model and its limits are the desktop hub's (ADR-0219 decision 18,
// ADR-0228, ADR-0229): every change is a version, and a change written
// over an earlier version is merged into what others wrote since, so two
// editors who changed different places both keep their work. What
// differs is who is asked: the organization's roles and a document's
// access decide who may read and write, where the hub asks its own
// participants.
package document

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Format is how a document's content is written.
type Format string

// The formats a document's content is in.
const (
	FormatMarkdown Format = "md"
	FormatHTML     Format = "html"
	FormatText     Format = "txt"
	// FormatCanvas is pages of drawn elements (ADR-0229).
	FormatCanvas Format = "canvas"
)

// Formats are the formats a document may be in.
var Formats = []Format{FormatMarkdown, FormatHTML, FormatText, FormatCanvas}

// Access is what the members of the organization may do to a document.
type Access string

// The accesses a document gives its organization's members.
const (
	// AccessEdit lets every member change the document.
	AccessEdit Access = "edit"
	// AccessView lets every member read it, and its author and the
	// organization's administrators change it.
	AccessView Access = "view"
)

// The limits on what a document says, the hub's: content is counted in
// bytes of UTF-8 and holds no control character but a tab or a line
// break; a title, a description and a folder's name in characters.
const (
	MaxContentBytes  = 128 << 10
	MaxTitleRunes    = 200
	MaxDescribeRunes = 1000
	MaxFolderRunes   = 200
	// PageSize is how many documents one list holds; the next page is
	// reached by the cursor the page carries.
	PageSize = 50
)

// Sentinel errors. The codes are the desktop hub's where the hub has the
// same refusal.
var (
	ErrTitle = errorx.NewWithCode(errorx.KindInvalidArgument, "document.title",
		fmt.Sprintf("a document needs a title of at most %d characters", MaxTitleRunes), map[string]string{"max": strconv.Itoa(MaxTitleRunes)})
	ErrDescription = errorx.NewWithCode(errorx.KindInvalidArgument, "document.description",
		fmt.Sprintf("a document's description is at most %d characters", MaxDescribeRunes), map[string]string{"max": strconv.Itoa(MaxDescribeRunes)})
	ErrFormat   = errorx.NewWithCode(errorx.KindInvalidArgument, "document.format", "a document's format is md, html, txt or canvas", nil)
	ErrTooLarge = errorx.NewWithCode(errorx.KindInvalidArgument, "document.too_large",
		fmt.Sprintf("a document's content is at most %d bytes (%d KiB)", MaxContentBytes, MaxContentBytes>>10), map[string]string{"kib": strconv.Itoa(MaxContentBytes >> 10)})
	ErrEncoding = errorx.NewWithCode(errorx.KindInvalidArgument, "document.encoding",
		"a document is text in UTF-8, with no control character but a tab or a line break", nil)
	ErrFolder = errorx.NewWithCode(errorx.KindInvalidArgument, "document.folder",
		fmt.Sprintf("a folder needs a name of at most %d characters", MaxFolderRunes), map[string]string{"max": strconv.Itoa(MaxFolderRunes)})
	ErrAccess = errorx.NewWithCode(errorx.KindInvalidArgument, "document.access", "access is edit or view", nil)
	ErrCursor = errorx.NewWithCode(errorx.KindInvalidArgument, "document.cursor", "the cursor is not one a page gave", nil)
	// ErrUnknown is a document the organization does not hold, or one of
	// another organization: the answer is the same, so it says nothing of
	// what another organization has.
	ErrUnknown       = errorx.NewWithCode(errorx.KindNotFound, "document.unknown", "no such document", nil)
	ErrUnknownFolder = errorx.NewWithCode(errorx.KindNotFound, "document.unknown_folder", "no such folder", nil)
	ErrFolderTaken   = errorx.NewWithCode(errorx.KindAlreadyExists, "document.folder_taken", "the organization has a folder of this name", nil)
	// ErrViewOnly is a change by a member who may only read the document.
	ErrViewOnly = errorx.NewWithCode(errorx.KindPermissionDenied, "document.view_only",
		"you may only read this document: its author or an administrator changes it", nil)
	// ErrConflict is a change written over an earlier version whose
	// place others have changed since, so it does not merge.
	ErrConflict = errorx.NewWithCode(errorx.KindAborted, "document.conflict",
		"the document changed where this was written since its version: "+
			"read the latest version and write it again over that", nil)
	ErrNoChange = errorx.NewWithCode(errorx.KindInvalidArgument, "document.no_change", "this changes nothing", nil)
	// ErrVersion is a change over a version the document never had.
	ErrVersion = errorx.NewWithCode(errorx.KindInvalidArgument, "document.version", "the document has no such version", nil)
)

// Folder is a named place for documents of an organization, with how many
// it holds.
type Folder struct {
	ID        string
	Name      string
	Documents int
}

// Summary is a document without its content, as a list shows it.
type Summary struct {
	ID          string
	Title       string
	Description string
	Format      Format
	// Folder is the ID of the folder the document is in, empty at the top.
	Folder string
	Access Access
	// Author is the participant that created the document and Editor the
	// one that last changed it, its author until another does.
	Author string
	Editor string
	// Version is the number of its latest version, 1 when created.
	Version   int
	CreatedAt time.Time
	ChangedAt time.Time
}

// Document is a document with its content.
type Document struct {
	Summary
	Content string
}

// Draft is what a member writes of a new document.
type Draft struct {
	Title       string
	Description string
	Content     string
	Format      Format
	// Folder is the folder's ID, empty for the top.
	Folder string
	Access Access
}

// Change is what a member changes of a document: each field that is set.
// Version is the version the change was written over; its content is
// merged into what others wrote since, and Version 0 writes it over the
// latest as it is.
type Change struct {
	Title       *string
	Description *string
	Content     *string
	// Folder moves the document into the folder with this ID; the empty
	// string moves it to the top.
	Folder  *string
	Access  *Access
	Version int
}

// Page is one page of documents, the latest change first. Next is the
// cursor of the page after it, empty on the last.
type Page struct {
	Documents []Summary
	Next      string
}

// Store keeps the documents of the organizations. Every read and write
// is of one organization, and one organization's document never reaches
// another's.
type Store interface {
	// Folders lists the organization's folders and how many documents each
	// holds, and how many are at the top.
	Folders(ctx context.Context, org grn.GRN) (folders []Folder, top int, err error)
	// CreateFolder makes a folder. A name the organization has is
	// ErrFolderTaken.
	CreateFolder(ctx context.Context, org grn.GRN, by, name string) (Folder, error)
	// List answers a page of the organization's documents: those of the
	// folder, those at the top where folder is "top", every one where it is
	// empty. before is the Next of the page before, empty for the first.
	List(ctx context.Context, org grn.GRN, folder, before string) (Page, error)
	// Get answers a document with its content.
	Get(ctx context.Context, org grn.GRN, id string) (Document, error)
	// Create keeps d as version 1, written by author, which the caller has
	// validated.
	Create(ctx context.Context, org grn.GRN, author string, d Draft) (Document, error)
	// Change applies c as editor and answers the document as it stands. A
	// member who is neither the author nor privileged changes a document
	// only where its access is edit; only the author and the privileged
	// change its access.
	Change(ctx context.Context, org grn.GRN, editor, id string, c Change, privileged bool) (Document, error)
	// MoveOwn puts every document of the organization that author made
	// into folder, the top where it is empty, and answers how many were
	// elsewhere. It writes no version: where a document is filed is not
	// its content. A folder the organization does not have is
	// ErrUnknownFolder.
	MoveOwn(ctx context.Context, org grn.GRN, author, folder string) (int, error)
}

// Valid answers d with its title trimmed, or why it cannot be kept.
func (d Draft) Valid() (Draft, error) {
	var err error
	if d.Title, err = Title(d.Title); err != nil {
		return Draft{}, err
	}
	if err := Description(d.Description); err != nil {
		return Draft{}, err
	}
	if !slices.Contains(Formats, d.Format) {
		return Draft{}, ErrFormat
	}
	if err := Content(d.Format, d.Content); err != nil {
		return Draft{}, err
	}
	if d.Access == "" {
		d.Access = AccessEdit
	}
	if err := d.Access.Valid(); err != nil {
		return Draft{}, err
	}
	return d, nil
}

// Valid says why a is no access, if it is none.
func (a Access) Valid() error {
	if a != AccessEdit && a != AccessView {
		return ErrAccess
	}
	return nil
}

// Title answers s trimmed as a title, or why it cannot be one.
func Title(s string) (string, error) {
	if !text(s) {
		return "", ErrEncoding
	}
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxTitleRunes {
		return "", ErrTitle
	}
	return s, nil
}

// Description says why s cannot be a description, if it cannot.
func Description(s string) error {
	if !text(s) {
		return ErrEncoding
	}
	if utf8.RuneCountInString(s) > MaxDescribeRunes {
		return ErrDescription
	}
	return nil
}

// FolderName answers s trimmed as a folder's name, or why it cannot be one.
func FolderName(s string) (string, error) {
	if !text(s) {
		return "", ErrEncoding
	}
	s = strings.TrimSpace(s)
	// A folder's name is one line, as the desktop's is, so a folder is
	// the same on both.
	if s == "" || utf8.RuneCountInString(s) > MaxFolderRunes || strings.ContainsAny(s, "\n\r\t") {
		return "", ErrFolder
	}
	return s, nil
}

// Content says why content cannot be kept in format, if it cannot: it is
// text of at most MaxContentBytes, and a canvas reads as pages of
// elements.
func Content(format Format, content string) error {
	if !text(content) {
		return ErrEncoding
	}
	if len(content) > MaxContentBytes {
		return ErrTooLarge
	}
	if format == FormatCanvas {
		_, err := ParseCanvas(content)
		return err
	}
	return nil
}

// Merge answers what the change that made base into changed does to
// current, the version others have since written, or ErrConflict where it
// has no place there.
func Merge(base, changed, current string) (string, error) {
	merged, ok := rebase(base, changed, current)
	if !ok {
		return "", ErrConflict
	}
	return merged, nil
}

// text reports whether s is UTF-8 with no control character but a tab
// or a line break.
func text(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0x7f
	})
}

// Apply answers cur with c applied by editor, and whether it is a new
// version of the content. old answers what the content of a version of
// the document was, for a change written over one that is not the
// latest. A member who is neither the document's author nor privileged
// changes it only where its access is edit, and never its access.
// Where the change moves the document, the caller has checked that the
// folder exists and sets Folder of the answer.
func Apply(cur Document, editor string, c Change, privileged bool, old func(version int) (string, error)) (next Document, newVersion bool, err error) {
	mine := cur.Author == editor || privileged
	if !mine && (cur.Access != AccessEdit || c.Access != nil) {
		return Document{}, false, ErrViewOnly
	}
	next = cur
	changed := false
	if c.Title != nil && *c.Title != next.Title {
		next.Title, changed = *c.Title, true
	}
	if c.Description != nil && *c.Description != next.Description {
		next.Description, changed = *c.Description, true
	}
	if c.Access != nil && *c.Access != next.Access {
		next.Access, changed = *c.Access, true
	}
	if c.Folder != nil && *c.Folder != next.Folder {
		next.Folder, changed = *c.Folder, true
	}
	if c.Content != nil {
		merged := *c.Content
		if c.Version != 0 && c.Version != cur.Version {
			if c.Version < 0 || c.Version > cur.Version {
				return Document{}, false, ErrVersion
			}
			base, err := old(c.Version)
			if err != nil {
				return Document{}, false, err
			}
			if merged, err = Merge(base, merged, cur.Content); err != nil {
				return Document{}, false, err
			}
		}
		if merged != cur.Content {
			if err := Content(cur.Format, merged); err != nil {
				return Document{}, false, err
			}
			next.Content, next.Version = merged, cur.Version+1
			changed, newVersion = true, true
		}
	}
	if !changed {
		return Document{}, false, ErrNoChange
	}
	next.Editor = editor
	return next, newVersion, nil
}
