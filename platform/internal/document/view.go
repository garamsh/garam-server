package document

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// MaxCalendarDays is the longest span a calendar view reads.
const MaxCalendarDays = 92

// ErrSpan is a calendar read without its span, or over a longer one.
var ErrSpan = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.span",
	"a calendar reads a span of at most 92 days, from and to both given", nil)

// ViewRead is one read of a view of a page's children: who reads it,
// the filter and sort that stand in for the view's own where set, the
// calendar's span and the cursor of the page before.
type ViewRead struct {
	Me       string
	Location *time.Location
	Filter   *[]cowork.Condition
	Sort     *[]cowork.SortKey
	From, To *time.Time
	After    string
}

// ViewAnswer is a page of rows, in the view's order, the board's
// columns with how many rows each holds in all, and the cursor of the
// next page.
type ViewAnswer struct {
	Layout cowork.Layout
	Rows   []Node
	Groups []ViewGroup
	Next   string
}

// ViewGroup is a column of a board and the size of it.
type ViewGroup struct {
	Key   string
	Count int
}

// QueryView opens children, the pages the page parent holds, in memory
// by the view of parent's sheet named id: every condition and sort of
// it is applied, a calendar is cut to its span and a board counted by
// column, and PageSize rows are answered after the cursor.
func QueryView(parent Node, id string, children []Node, r ViewRead) (ViewAnswer, error) {
	sheet := parent.SheetOf()
	i := slices.IndexFunc(sheet.Views, func(v cowork.View) bool { return v.ID == id })
	if i < 0 {
		return ViewAnswer{}, ErrUnknownView
	}
	view := sheet.Views[i]
	defs := cowork.Definitions(&sheet)
	q := view.Query
	if r.Filter != nil {
		q.Filter = *r.Filter
	}
	if r.Sort != nil {
		q.Sort = *r.Sort
	}
	loc := r.Location
	if loc == nil {
		loc = time.UTC
	}
	compiled, err := q.Compile(defs, cowork.Context{Me: r.Me, Location: loc})
	if err != nil {
		return ViewAnswer{}, err
	}
	byID := make(map[string]Node, len(children))
	rows := make([]cowork.Row, 0, len(children))
	for _, c := range children {
		byID[c.ID] = c
		rows = append(rows, rowOf(c, defs))
	}
	rows = compiled.Apply(rows)
	out := ViewAnswer{Layout: view.Layout}
	switch view.Layout {
	case cowork.LayoutBoard:
		def, ok := defs[view.GroupBy]
		if !ok {
			return ViewAnswer{}, cowork.ErrView
		}
		for _, g := range cowork.GroupBy(def, rows) {
			out.Groups = append(out.Groups, ViewGroup{Key: g.Key, Count: len(g.Rows)})
		}
	case cowork.LayoutCalendar:
		def, ok := defs[view.DateBy]
		if !ok {
			return ViewAnswer{}, cowork.ErrView
		}
		if r.From == nil || r.To == nil || r.To.Before(*r.From) ||
			r.To.Sub(*r.From) > MaxCalendarDays*24*time.Hour {
			return ViewAnswer{}, ErrSpan
		}
		rows = cowork.Within(def, rows, *r.From, *r.To, loc)
	}
	page, next, err := compiled.Page(rows, r.After, cowork.PageSize)
	if err != nil {
		return ViewAnswer{}, err
	}
	for _, row := range page {
		out.Rows = append(out.Rows, byID[row.ID])
	}
	out.Next = next
	return out, nil
}

// rowOf is what a view filters and sorts of the child c. A file's size
// and type are its file's, and any other page's its own.
func rowOf(c Node, defs cowork.Defined) cowork.Row {
	row := cowork.Row{
		ID: c.ID, Title: c.Title, Position: c.Position, Values: defs.Fit(c.Properties.Values(defs)),
		Changed: c.ChangedAt, Size: c.Size, Type: string(c.Kind),
	}
	if c.File != nil {
		row.Size, row.Type = int64(c.File.Bytes), c.File.MediaType
	}
	return row
}

// ErrUnknownView is a view the page's sheet does not have.
var ErrUnknownView = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_view", "the page has no such view", nil)

// Matches says whether a page answers a search: every word of query is
// in its body, or begins a word of its title, ignoring case.
func Matches(n Node, query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return false
	}
	title := strings.FieldsFunc(strings.ToLower(n.Title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	body := strings.ToLower(n.Body)
	for _, w := range words {
		if strings.Contains(body, w) {
			continue
		}
		if slices.ContainsFunc(title, func(t string) bool { return strings.HasPrefix(t, w) }) {
			continue
		}
		return false
	}
	return true
}

// Links says whether a page's body links the page id.
func (n Node) LinksTo(id string) bool { return slices.Contains(n.Links, id) }

// MaxScan is the most pages one search, backlink read or agenda opens.
const MaxScan = 20 * ScanBatch

// Names says whether a page names me: as its assignee, its accountable
// or one of its attendees.
func Names(n Node, me string) bool { return len(rolesOf(n.Built(), me)) > 0 }

// Find opens the pages of the organization in memory, the latest
// change first, in batches, and answers those visible that keep says
// yes to, at most max of them. It stops at max answers or at MaxScan
// pages read (ADR-0356 decisions 5 and 6).
func Find(ctx context.Context, store NodeStore, org grn.GRN, visible Visible, keep func(Node) bool, max int) ([]Node, error) {
	var out []Node
	var after Cursor
	for read := 0; read < MaxScan && len(out) < max; read += ScanBatch {
		batch, err := store.Scan(ctx, org, after, ScanBatch)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		last := batch[len(batch)-1]
		after = Cursor{At: last.ChangedAt, ID: last.ID}
		kept := batch[:0:0]
		for _, n := range batch {
			if keep(n) {
				kept = append(kept, n)
			}
		}
		if kept, err = visible(ctx, kept); err != nil {
			return nil, err
		}
		for _, n := range kept {
			if len(out) == max {
				break
			}
			out = append(out, n)
		}
		if len(batch) < ScanBatch {
			break
		}
	}
	return out, nil
}
