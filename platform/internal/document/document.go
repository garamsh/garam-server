// Package document owns an organization's Cowork: a tree of typed nodes
// in drawers, with a trash, the bots' memory and every node's history
// (ADR-0287). The documents and folders of ADR-0277 were moved into it
// as its pages, canvases and drawers (ADR-0300).
//
// A body keeps the desktop hub's limits and merge (ADR-0219 decision 18,
// ADR-0228, ADR-0229): every change is a version, and a change written
// over an earlier version is merged into what others wrote since, so two
// editors who changed different places both keep their work.
package document

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

// The actions a route of the Cowork asks of a caller (ADR-0277).
// Reading is ActionRead, commenting on a page ActionComment; writing a
// document, or changing one a member may edit, is ActionWrite.
const (
	ActionRead    = "iam:document.read"
	ActionComment = "iam:document.comment"
	ActionWrite   = "iam:document.write"
)

// Format is how a body is written.
type Format string

// The formats a body is in.
const (
	FormatMarkdown Format = "md"
	// FormatCanvas is pages of drawn elements (ADR-0229).
	FormatCanvas Format = "canvas"
)

// MaxContentBytes is the most a body holds, counted in bytes of UTF-8;
// it holds no control character but a tab or a line break.
const MaxContentBytes = 128 << 10

// Sentinel errors. The codes are the desktop hub's where the hub has the
// same refusal.
var (
	ErrTooLarge = errorx.NewWithCode(errorx.KindInvalidArgument, "document.too_large",
		fmt.Sprintf("a document's content is at most %d bytes (%d KiB)", MaxContentBytes, MaxContentBytes>>10), map[string]string{"kib": strconv.Itoa(MaxContentBytes >> 10)})
	ErrEncoding = errorx.NewWithCode(errorx.KindInvalidArgument, "document.encoding",
		"a document is text in UTF-8, with no control character but a tab or a line break", nil)
	// ErrConflict is a change written over an earlier version whose
	// place others have changed since, so it does not merge.
	ErrConflict = errorx.NewWithCode(errorx.KindAborted, "document.conflict",
		"the document changed where this was written since its version: "+
			"read the latest version and write it again over that", nil)
	ErrNoChange = errorx.NewWithCode(errorx.KindInvalidArgument, "document.no_change", "this changes nothing", nil)
	// ErrVersion is a change over a version the document never had.
	ErrVersion = errorx.NewWithCode(errorx.KindInvalidArgument, "document.version", "the document has no such version", nil)
)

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
