package document

import (
	"context"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A page's or a canvas's body is also held as Yjs state, so the people
// editing it on screen exchange Yjs updates and every edit converges
// (ADR-0338). The body stays the text of that state, so a list, a
// search or a bot's read needs no Yjs. A write of a whole body over a
// version, as a bot, the CLI or an import makes, is merged by rebase as
// before and then made the state's by one update.

// FoldAfter is how many updates come after a node's state before they
// are folded into it, and FoldIdle how long without one does it sooner.
// A fold keeps the updates and the state it went on from: they are the
// page's history (ADR-0380).
const (
	FoldAfter = 500
	FoldIdle  = 10 * time.Minute
)

// Sentinel errors of live editing.
var (
	// ErrNotLive is a live edit of a node whose body is not held as
	// Yjs state.
	ErrNotLive = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_live",
		"only a page or a canvas is edited live", nil)
	// ErrLiveUpdate is an update Yjs cannot read, or one that builds on
	// edits the node does not hold: the editor joins again from the
	// node's state.
	ErrLiveUpdate = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.live_update",
		"the update does not apply to this node's content: join again from its state", nil)
)

// Engine holds content as Yjs state.
type Engine interface {
	// Open answers the content state holds, which may be empty.
	Open(state []byte) (LiveDoc, error)
	// TakeBack answers the update that undoes, of the updates made after
	// state, the ones mine flags, and keeps the others' work.
	TakeBack(state []byte, updates [][]byte, mine []bool) ([]byte, error)
}

// LiveDoc is one node's Yjs state held open in the engine. It is used
// by one caller at a time.
type LiveDoc interface {
	// Apply merges an update. Bytes Yjs cannot decode are refused.
	Apply(update []byte) error
	// Pending reports whether an applied update waits on one the state
	// does not hold.
	Pending() (bool, error)
	// State answers the whole state as one update.
	State() ([]byte, error)
	// StateVector answers which edits of each client the state holds,
	// in Yjs's encoding.
	StateVector() ([]byte, error)
	// Diff answers, as one update, what the state holds that the state
	// vector does not.
	Diff(vector []byte) ([]byte, error)
	// Text answers the content as text.
	Text() (string, error)
	// Breaks answers the ID of each line break of the text, in order.
	Breaks() ([]string, error)
	// IDs answers the ID of the character at each offset of the text.
	IDs(offsets []int) ([]string, error)
	// Offsets answers where characters stand now, in pairs: the first of
	// a pair by the offset before it and the second by the one after. A
	// deleted one answers where it stood, and an unknown one -1.
	Offsets(ends []string) ([]int, error)
	// Edit applies delta in one step and answers the update it made.
	Edit(delta []Op) ([]byte, error)
	// Close releases the content.
	Close()
}

// Op is one step of a delta over the content: keep Retain units, remove
// Delete units, or put Insert in. A unit is a UTF-16 code unit, as Yjs
// counts.
type Op struct {
	Retain int    `json:"retain,omitempty"`
	Delete int    `json:"delete,omitempty"`
	Insert string `json:"insert,omitempty"`
}

// LiveStore keeps the Yjs state of the organizations' pages and
// canvases. Every method is scoped to one organization, and a node of
// another answers as unknown; a node that is not a page or a canvas, or
// is reserved or in the trash, is refused.
type LiveStore interface {
	// JoinLive answers a node's whole state as one update, for an
	// editor that opens it.
	JoinLive(ctx context.Context, org grn.GRN, id string) (LiveSync, error)
	// PushLive merges an editor's update into a node's state and makes
	// its text the node's body, as a version of the editor's.
	PushLive(ctx context.Context, org grn.GRN, editor, id string, update []byte) (LivePush, error)
	// LiveSince answers, as one update, what a node's state holds that
	// an editor holding the state vector does not.
	LiveSince(ctx context.Context, org grn.GRN, id string, vector []byte) (LiveSync, error)
	// CheckLive refuses a node that is not a page or a canvas the
	// organization's members reach, as the other methods do, and reads
	// nothing else.
	CheckLive(ctx context.Context, org grn.GRN, id string) error
	// Writing answers the blocks of a node bots are writing now.
	Writing(ctx context.Context, org grn.GRN, id string) ([]WritingMark, error)
}

// LiveEvent is one thing that happened to a node: an update kept at
// Revision, or, where one of them is set, the blocks a bot is writing,
// a page whose fields or place changed, the node itself or a child, or
// where a person is in it.
type LiveEvent struct {
	Update   []byte
	Revision int64
	Writing  *WritingMark
	Page     *PageChange
	Caret    *Caret
}

// PageChange is a page a write other than to its body alone moved on to
// Version.
type PageChange struct {
	ID      string
	Version int
}

// LiveFeed delivers the updates kept for a node to whoever follows it,
// whichever process kept them, and the places announced to it. It is
// best effort and keeps nothing: it begins when a follower does, and
// one that falls behind loses events,
// which its revisions show, so it reads what it missed through
// LiveStore.LiveSince.
type LiveFeed interface {
	CaretAnnouncer
	// Follow delivers the node's updates on the channel until stop is
	// called or ctx is done.
	Follow(ctx context.Context, node string) (events <-chan LiveEvent, stop func())
}

// LiveSync is what an editor is sent to hold a node's state: one update
// and the revision it brings the editor to.
type LiveSync struct {
	Update   []byte
	Revision int64
}

// LivePush is a node once an editor's update is merged, and the
// revision the update was kept at.
type LivePush struct {
	Node     Node
	Revision int64
}

// Live reports whether a node of type t keeps its body as Yjs state:
// a page and a canvas do (ADR-0338 decision 4).
func Live(t NodeKind) bool { return t == NodePage || t == NodeCanvas }

// LiveState is a node's Yjs state as kept: the folded state, the
// updates after it in order, and the revision of the last of them,
// which moves by one with every update.
type LiveState struct {
	State    []byte
	Updates  [][]byte
	Revision int64
}

// Seed answers the state of a node whose body was written before it
// was held as Yjs state: one update inserting body.
func Seed(e Engine, body string) ([]byte, error) {
	c, err := e.Open(nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if body != "" {
		if _, err := c.Edit([]Op{{Insert: body}}); err != nil {
			return nil, err
		}
	}
	return c.State()
}

// open opens s with every update after its state applied.
func open(e Engine, s LiveState) (LiveDoc, error) {
	c, err := e.Open(s.State)
	if err != nil {
		return nil, err
	}
	for _, u := range s.Updates {
		if err := c.Apply(u); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

// ApplyUpdate answers the body of a node of type t once an editor's
// update is merged into s. It refuses an update Yjs cannot read or that
// waits on edits s does not hold, and one that leaves a body the node
// may not keep.
func ApplyUpdate(e Engine, t NodeKind, s LiveState, update []byte) (string, error) {
	if !Live(t) {
		return "", ErrNotLive
	}
	c, err := open(e, s)
	if err != nil {
		return "", err
	}
	defer c.Close()
	if err := c.Apply(update); err != nil {
		return "", ErrLiveUpdate
	}
	if pending, err := c.Pending(); err != nil {
		return "", err
	} else if pending {
		return "", ErrLiveUpdate
	}
	body, err := c.Text()
	if err != nil {
		return "", err
	}
	if err := BodyOf(t, body); err != nil {
		return "", err
	}
	return body, nil
}

// TextUpdate answers the one update that makes the text s holds into
// text: the changes between the two, each where it stands, so an editor
// that changed elsewhere meanwhile keeps its edit. A page's lines that
// stay keep their line breaks, and so their block IDs. It answers nil
// where s already holds text.
func TextUpdate(e Engine, t NodeKind, s LiveState, text string) ([]byte, error) {
	c, err := open(e, s)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	cur, err := c.Text()
	if err != nil {
		return nil, err
	}
	if cur == text {
		return nil, nil
	}
	if t == NodePage {
		return c.Edit(lineDelta(cur, text))
	}
	var d delta
	d.diff(cur, text)
	return c.Edit(d.steps())
}

// Missing answers, as one update, what s holds that an editor holding
// the state vector does not: what it missed while away.
func Missing(e Engine, s LiveState, vector []byte) ([]byte, error) {
	c, err := open(e, s)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	u, err := c.Diff(vector)
	if err != nil {
		return nil, ErrLiveUpdate
	}
	return u, nil
}

// TextOf answers the text s holds.
func TextOf(e Engine, s LiveState) (string, error) {
	c, err := open(e, s)
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.Text()
}

// Fold answers s's state with every update after it merged in.
func Fold(e Engine, s LiveState) ([]byte, error) {
	c, err := open(e, s)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.State()
}

// units is how many UTF-16 code units s is.
func units(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		n += utf16.RuneLen(r)
		s = s[size:]
	}
	return n
}
