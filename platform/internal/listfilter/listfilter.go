// Package listfilter holds the page a list call is scoped by, the
// opaque token that reaches the next one, and the text a search
// narrows a list by. Every list of the browser API pages the same way:
// pageSize and pageToken in, nextPageToken out (#2957).
package listfilter

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxPageSize bounds one page of a list that names no bound of its
// own; a list that does passes its own to ParsePage.
const MaxPageSize = 100

// ErrToken refuses a page token no page of the list answered. It never
// repeats the token: a message built from what was submitted repeats it
// back.
var ErrToken = errorx.NewWithCode(errorx.KindInvalidArgument, "page.token_invalid",
	"pageToken is not one a page of this list answered", nil)

// Cursor names the last entry a page held: the value the list is
// ordered by and the entry's id, so entries that share an ordering
// value are neither skipped nor repeated between pages. A list ordered
// by its id alone leaves Key empty. The zero Cursor is the start.
type Cursor struct {
	Key string
	ID  string
}

// At is the cursor of an entry ordered by its time.
func At(t time.Time, id string) Cursor {
	return Cursor{Key: t.UTC().Format(time.RFC3339Nano), ID: id}
}

// IsZero says whether c is the start of the list.
func (c Cursor) IsZero() bool {
	return c == Cursor{}
}

// Time answers the time an At cursor holds, refusing with ErrToken one
// that holds none.
func (c Cursor) Time() (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, c.Key)
	if err != nil {
		return time.Time{}, ErrToken
	}
	return t, nil
}

// Token answers c as the opaque string a caller sends back as
// pageToken.
func (c Cursor) Token() string {
	b, _ := json.Marshal([2]string{c.Key, c.ID})
	return base64.RawURLEncoding.EncodeToString(b)
}

// Filter scopes a List call: at most Limit entries, 0 meaning no
// limit, ordered after the entry After names.
type Filter struct {
	Limit int
	After Cursor
}

// Page is the page a caller asked for: Size entries, from where the
// page before ended.
type Page struct {
	Size  int
	After Cursor
}

// ParsePage builds a Page from the pageSize and pageToken a caller
// supplied, each nil where the caller sent none. A size of 0, or one
// above bound, is bound, so a caller never reads a list whole by
// asking for nothing; a negative one is refused. A token that does not
// decode is refused with ErrToken. This is the boundary the values
// cross (runtime-safety.md §Trust boundaries).
func ParsePage(size *int32, token *string, bound int) (Page, error) {
	p := Page{Size: bound}
	if size != nil {
		if *size < 0 {
			return Page{}, errorx.New(errorx.KindOutOfRange, "pageSize must not be negative")
		}
		if *size > 0 && int(*size) < bound {
			p.Size = int(*size)
		}
	}
	if token == nil || *token == "" {
		return p, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*token)
	if err != nil {
		return Page{}, ErrToken
	}
	var parts [2]string
	if err := json.Unmarshal(raw, &parts); err != nil || parts[1] == "" {
		return Page{}, ErrToken
	}
	p.After = Cursor{Key: parts[0], ID: parts[1]}
	return p, nil
}

// Filter answers the read that serves p: one entry more than the page,
// so Cut can tell whether another page follows.
func (p Page) Filter() Filter {
	return Filter{Limit: p.Size + 1, After: p.After}
}

// Cut trims rows, read with p's Filter, to p's size, and answers the
// token of the next page, nil when rows held no more than the page.
func Cut[T any](rows []T, p Page, cursor func(T) Cursor) ([]T, *string) {
	if len(rows) <= p.Size {
		return rows, nil
	}
	rows = rows[:p.Size]
	token := cursor(rows[len(rows)-1]).Token()
	return rows, &token
}

// NeedleMaxLength bounds the text a search matches, in characters.
const NeedleMaxLength = 100

// Needle is the text a search finds names and identifiers by: trimmed,
// and from 1 to NeedleMaxLength characters.
type Needle struct {
	text string
}

// ParseNeedle builds a Needle from the text a caller typed, refusing
// one that is blank or longer than NeedleMaxLength once trimmed. Like
// ErrToken, the refusal never repeats what it was given.
func ParseNeedle(q string) (Needle, error) {
	text := strings.TrimSpace(q)
	if text == "" || utf8.RuneCountInString(text) > NeedleMaxLength {
		return Needle{}, errorx.New(errorx.KindInvalidArgument,
			"q must hold 1 to "+strconv.Itoa(NeedleMaxLength)+" characters")
	}
	return Needle{text: text}, nil
}

// Text answers the needle as typed, trimmed.
func (n Needle) Text() string {
	return n.text
}
