package document

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sergi/go-diff/diffmatchpatch"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Everything said about a page is a comment, in a conversation on some
// of its words or on the page as a whole (garam ADR-0379, ADR-0383).
// lib/cowork holds the rules for where the words are; this file holds
// them to a page's Yjs state and to a copy's text.

// The limits of a page's comments that lib/cowork does not name.
const (
	// PageComments is how many of a page's latest comments a read of it
	// answers, oldest first.
	PageComments = 200
	// ThreadsPerPage is how many conversations a list answers.
	ThreadsPerPage = 100
	// MaxMentions is how many people and bots one comment tells of the
	// mention.
	MaxMentions = 50
)

// Sentinel errors of comments.
var (
	ErrUnknownComment = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_comment", "the page has no such comment", nil)
	ErrCommentAuthor  = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.comment_author",
		"its writer alone changes a comment, and its writer or whoever manages the page deletes it", nil)
	ErrThreadResolved = errorx.NewWithCode(errorx.KindAborted, "cowork.thread_resolved",
		"the conversation is resolved: reopen it to reply", nil)
	ErrNotThread = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.thread",
		"a conversation is resolved and reopened by its first comment", nil)
	ErrThreads = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.threads",
		fmt.Sprintf("a page holds at most %d open conversations of %d comments each", cowork.MaxThreads, cowork.MaxThreadComments),
		map[string]string{"max": strconv.Itoa(cowork.MaxThreads), "comments": strconv.Itoa(cowork.MaxThreadComments)})
	ErrCommentChange = errorx.New(errorx.KindInvalidArgument, "change a comment's body or resolve its conversation, one of the two")
)

// Comment is one thing said about a page.
type Comment struct {
	ID string
	// Thread is the conversation it is in, by its first comment's ID.
	Thread string
	Author string
	// Name is the author's nickname or the bot's name.
	Name string
	Bot  bool
	// On is the errand its author wrote it on, nil on any other.
	On   *ErrandAuthor
	Body string
	At   time.Time
	// EditedAt is when its writer last changed it, nil where they did not.
	EditedAt *time.Time
	// Deleted is a first comment that is gone and has replies.
	Deleted bool
	// Resolved is who resolved the conversation it began, nil while that
	// is open.
	Resolved *Resolution
	// Unreached is whom the write newly mentions and did not tell.
	Unreached []string
	// Outside is whether outside words are in it, true where garam
	// cannot tell.
	Outside bool
}

// Resolution is who resolved a conversation.
type Resolution struct {
	By   string
	Name string
	At   time.Time
}

// Thread is a conversation.
type Thread struct {
	First  Comment
	Count  int
	LastAt time.Time
	// Place is where its words stand, nil for one about the whole page.
	Place *PlaceNow
}

// PlaceNow is where a conversation's words stand in the body read with
// it. Span is nil where they are lost, and Block is ” on a copy.
type PlaceNow struct {
	Quote string
	Span  *cowork.Span
	Block string
}

// Place is what is kept of the words a conversation is on: the words,
// and where they stand, on an organization's page by the IDs of their
// first and last characters in its Yjs state, which is what a relative
// position is, and on a copy by offsets.
type Place struct {
	Quote cowork.Quote `json:"quote"`
	Ends  *[2]string   `json:"ends,omitempty"`
	Span  *cowork.Span `json:"span,omitempty"`
}

// CommentList is what a reader of a page's comments is answered. Version
// is the one whose body the places are in, and Revision the comments'.
type CommentList struct {
	Comments []Comment
	Threads  []Thread
	Version  int
	Revision int64
	Next     *string
}

// CommentsState is what tells a reader of a page its comments changed.
type CommentsState struct {
	Open     int
	Revision int64
}

// CommentQuery is which conversations are asked for: the one Thread
// names, or a page of the open or of the resolved ones.
type CommentQuery struct {
	Thread   string
	Resolved bool
	Page     listfilter.Page
}

// PlaceDraft is the words a new conversation is on, and what says which
// of several is meant: the block they start in, or where they start in
// the body at Version, the latest where it is 0.
type PlaceDraft struct {
	Quote   cowork.Quote
	Block   string
	At      *int
	Version int
}

// CommentDraft is what is to be said: a reply in Thread, or a new
// conversation on Place, or on the whole page where that is nil.
type CommentDraft struct {
	Body   string
	Thread string
	Place  *PlaceDraft
}

// Valid checks what is to be said.
func (d CommentDraft) Valid() error {
	if err := cowork.CheckComment(d.Body); err != nil {
		return err
	}
	if d.Thread != "" && d.Place != nil {
		return cowork.ErrPlace
	}
	return nil
}

// CommentChange changes a comment's words, or resolves or reopens the
// conversation it began.
type CommentChange struct {
	Body     *string
	Resolved *bool
}

// Valid checks a change.
func (c CommentChange) Valid() error {
	if (c.Body == nil) == (c.Resolved == nil) {
		return ErrCommentChange
	}
	if c.Body != nil {
		return cowork.CheckComment(*c.Body)
	}
	return nil
}

// CommentsOn is what comments are on: a page of an organization, a copy
// as its owner names it, or a copy as the share of a recipient names it.
type CommentsOn struct {
	Org  grn.GRN
	Node string

	Owner, Source string

	Recipient, Share string
}

// CommentTelling is what the policy service answered before a comment is
// written, since no transaction waits for it (ADR-0373).
type CommentTelling struct {
	// Readers is whether each person or bot it was asked about may read
	// the page. A write that tells one it was not asked about answers
	// UnaskedReadersError. A copy's readers are its owner and its
	// recipients, and nobody is asked.
	Readers map[string]bool
	// Refused is why the writer may not mention someone, by whom. It
	// holds where the write newly mentions them.
	Refused map[string]error
}

// UnaskedReadersError is a comment that would tell people or bots nobody asked
// the policy service about. The caller asks, and writes again.
type UnaskedReadersError struct{ Who []string }

func (e *UnaskedReadersError) Error() string {
	return "whether " + strings.Join(e.Who, ", ") + " may read the page was not asked"
}

// CommentStore keeps what is said about pages.
type CommentStore interface {
	// ShareOn answers what the share of recipient is of.
	ShareOn(ctx context.Context, recipient, share string) (CommentsOn, error)
	// Comments answers the conversations of a page.
	Comments(ctx context.Context, on CommentsOn, q CommentQuery) (CommentList, error)
	// Comment begins a conversation or replies in one.
	Comment(ctx context.Context, on CommentsOn, author string, d CommentDraft, t CommentTelling) (Comment, error)
	// ChangeComment changes the author's own comment, or resolves or
	// reopens a conversation as anyone.
	ChangeComment(ctx context.Context, on CommentsOn, who, id string, c CommentChange, t CommentTelling) (Comment, error)
	// DeleteComment deletes who's own comment, or anyone's where who
	// manages the page.
	DeleteComment(ctx context.Context, on CommentsOn, who, id string, manages bool) error
	// CommentsStates answers the state of the comments of each of the
	// organization's pages ids.
	CommentsStates(ctx context.Context, org grn.GRN, ids []string) (map[string]CommentsState, error)
}

// NewMentions answers whom a comment by author mentions that before did
// not, in the order they stand.
func NewMentions(author, before, after string) []string {
	old := Mentions(before)
	return slices.DeleteFunc(Mentions(after), func(who string) bool { return who == author || slices.Contains(old, who) })
}

// Body is a page's text with what its conversations are held to.
type Body struct {
	text string
	// doc is the page's Yjs state, nil for a copy, and starts and ids the
	// offset each of its blocks begins at and its ID.
	doc    LiveDoc
	starts []int
	ids    []string
}

// CopyBody is the body of a copy.
func CopyBody(text string) *Body { return &Body{text: text} }

// PageBody is the body of the page whose state is s, to be closed.
func PageBody(e Engine, s LiveState) (*Body, error) {
	d, err := open(e, s)
	if err != nil {
		return nil, err
	}
	b := &Body{doc: d}
	if b.text, err = d.Text(); err == nil {
		b.ids, err = d.Breaks()
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	b.ids = slices.Insert(b.ids, 0, FirstBlock)
	at := 0
	for line := range strings.SplitSeq(b.text, "\n") {
		b.starts = append(b.starts, at)
		at += units(line) + 1
	}
	return b, nil
}

// Close releases the page's state.
func (b *Body) Close() {
	if b.doc != nil {
		b.doc.Close()
	}
}

// block answers where the block id stands with the break after it.
func (b *Body) block(id string) (cowork.Span, bool) {
	i := slices.Index(b.ids, id)
	if i < 0 || i >= len(b.starts) {
		return cowork.Span{}, false
	}
	if i+1 < len(b.starts) {
		return cowork.Span{Start: b.starts[i], End: b.starts[i+1]}, true
	}
	return cowork.Span{Start: b.starts[i], End: units(b.text) + 1}, true
}

// blockAt answers the ID of the block the offset is in, none on a copy.
func (b *Body) blockAt(at int) string {
	i := sort.SearchInts(b.starts, at+1) - 1
	if i < 0 || i >= len(b.ids) {
		return ""
	}
	return b.ids[i]
}

// hold answers places held to the spans.
func (b *Body) hold(quotes []cowork.Quote, spans []cowork.Span) ([]Place, error) {
	out := make([]Place, len(spans))
	if b.doc == nil {
		for i := range spans {
			out[i] = Place{Quote: quotes[i], Span: &spans[i]}
		}
		return out, nil
	}
	at := make([]int, 0, 2*len(spans))
	for _, s := range spans {
		at = append(at, s.Start, s.End-1)
	}
	ids, err := b.doc.IDs(at)
	if err != nil {
		return nil, err
	}
	for i := range spans {
		out[i] = Place{Quote: quotes[i], Ends: &[2]string{ids[2*i], ids[2*i+1]}}
	}
	return out, nil
}

// carried answers where what the places are held to was carried to.
func (b *Body) carried(places []Place) ([]cowork.Span, error) {
	out := make([]cowork.Span, len(places))
	var ends []string
	var of []int
	for i, p := range places {
		switch {
		case p.Span != nil:
			out[i] = *p.Span
		case p.Ends != nil && b.doc != nil:
			ends, of = append(ends, p.Ends[0], p.Ends[1]), append(of, i)
		}
	}
	if len(ends) == 0 {
		return out, nil
	}
	at, err := b.doc.Offsets(ends)
	if err != nil {
		return nil, err
	}
	for k, i := range of {
		out[i] = cowork.Span{Start: at[2*k], End: at[2*k+1]}
	}
	return out, nil
}

// Pin answers the place a new conversation is to be held to. earlier is
// the page at the version the draft's offset is in, nil for this one.
func (b *Body) Pin(d PlaceDraft, earlier *Body) (Place, error) {
	h := cowork.Hint{At: d.At}
	if d.At != nil && earlier != nil {
		var err error
		if h.At, err = b.latest(d, earlier); err != nil {
			return Place{}, err
		}
	}
	if d.Block != "" {
		within, ok := b.block(d.Block)
		if !ok {
			return Place{}, cowork.ErrPlaceGone
		}
		h.Within = &within
	}
	s, q, err := cowork.Pin(b.text, d.Quote, h)
	if err != nil {
		return Place{}, err
	}
	held, err := b.hold([]cowork.Quote{q}, []cowork.Span{s})
	if err != nil {
		return Place{}, err
	}
	return held[0], nil
}

// latest carries the draft's offset from an earlier version of the page
// to b, as a conversation begun there would have been. It answers nil
// where the words did not stand at it, which then says nothing, and
// ErrPlaceGone where they did and stand there no more: the same words
// elsewhere are not the ones that were shown.
func (b *Body) latest(d PlaceDraft, earlier *Body) (*int, error) {
	s, q, err := cowork.Pin(earlier.text, d.Quote, cowork.Hint{At: d.At})
	if err != nil || s.Start != *d.At {
		return nil, nil
	}
	held, err := earlier.hold([]cowork.Quote{q}, []cowork.Span{s})
	if err != nil {
		return nil, err
	}
	spans, err := b.carried(held)
	if err != nil {
		return nil, err
	}
	now, ok := cowork.Hold(b.text, spans[0], q)
	if !ok || now.End-now.Start != units(q.Text) || !b.says(now, q.Text) {
		return nil, cowork.ErrPlaceGone
	}
	return &now.Start, nil
}

// says is whether the words stand at s.
func (b *Body) says(s cowork.Span, words string) bool {
	at, _, err := cowork.Pin(b.text, cowork.Quote{Text: words}, cowork.Hint{At: &s.Start})
	return err == nil && at == s
}

// Hold answers where the places stand now, and those that were found by
// their words and are to be kept anew, by their index.
func (b *Body) Hold(places []Place) ([]PlaceNow, map[int]Place, error) {
	carried, err := b.carried(places)
	if err != nil {
		return nil, nil, err
	}
	out := make([]PlaceNow, len(places))
	var moved []int
	var quotes []cowork.Quote
	var spans []cowork.Span
	for i, p := range places {
		out[i].Quote = p.Quote.Text
		s, ok := cowork.Hold(b.text, carried[i], p.Quote)
		if !ok {
			continue
		}
		out[i].Span, out[i].Block = &s, b.blockAt(s.Start)
		if s != carried[i] {
			moved, quotes, spans = append(moved, i), append(quotes, p.Quote), append(spans, s)
		}
	}
	again, err := b.hold(quotes, spans)
	if err != nil {
		return nil, nil, err
	}
	anew := make(map[int]Place, len(moved))
	for k, i := range moved {
		anew[i] = again[k]
	}
	return out, anew, nil
}

// CarryPlace is a copy's place once its body from became to.
func CarryPlace(p Place, runs []cowork.Run) Place {
	if p.Span != nil {
		s := cowork.Carry(*p.Span, runs)
		p.Span = &s
	}
	return p
}

// KeptRuns are the stretches of the body from that to keeps, in UTF-16
// code units.
func KeptRuns(from, to string) []cowork.Run {
	var out []cowork.Run
	var a, b int
	for _, d := range diffs(from, to) {
		n := units(d.Text)
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			out = append(out, cowork.Run{From: a, To: b, Len: n})
			a, b = a+n, b+n
		case diffmatchpatch.DiffDelete:
			a += n
		case diffmatchpatch.DiffInsert:
			b += n
		}
	}
	return out
}
