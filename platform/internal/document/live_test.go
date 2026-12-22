package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
)

// server is what the platform keeps of one page: its Yjs state and the
// updates after it, and the body that is its text.
type server struct {
	t     *testing.T
	e     document.Engine
	typ   document.NodeKind
	state document.LiveState
	body  string
}

func newServer(t *testing.T, typ document.NodeKind, body string) *server {
	t.Helper()
	e, err := yjs.New()
	require.NoError(t, err)
	seed, err := document.Seed(e, body)
	require.NoError(t, err)
	return &server{t: t, e: e, typ: typ, state: document.LiveState{State: seed}, body: body}
}

// push takes an editor's update as the platform does, or answers why
// not.
func (s *server) push(update []byte) error {
	body, err := document.ApplyUpdate(s.e, s.typ, s.state, update)
	if err != nil {
		return err
	}
	s.keep(update, body)
	return nil
}

func (s *server) keep(update []byte, body string) {
	s.state.Updates = append(s.state.Updates, update)
	s.state.Revision++
	s.body = body
}

// write takes a whole body written over the text base, as a bot's write
// over a version is: merged by rebase, then made the state's by one
// update.
func (s *server) write(base, changed string) error {
	merged, err := document.Merge(base, changed, s.body)
	if err != nil {
		return err
	}
	u, err := document.TextUpdate(s.e, s.typ, s.state, merged)
	require.NoError(s.t, err)
	if u != nil {
		s.keep(u, merged)
	}
	return nil
}

// editor is a person's editor holding its own copy of the page.
type editor struct {
	t   *testing.T
	doc document.LiveDoc
}

// join opens an editor from the page's state as the platform answers
// it.
func (s *server) join() *editor {
	s.t.Helper()
	state, err := document.Fold(s.e, s.state)
	require.NoError(s.t, err)
	d, err := s.e.Open(state)
	require.NoError(s.t, err)
	s.t.Cleanup(d.Close)
	return &editor{t: s.t, doc: d}
}

func (ed *editor) edit(delta ...document.Op) []byte {
	ed.t.Helper()
	u, err := ed.doc.Edit(delta)
	require.NoError(ed.t, err)
	return u
}

func (ed *editor) receive(update []byte) {
	ed.t.Helper()
	require.NoError(ed.t, ed.doc.Apply(update))
}

// catchUp asks the platform for what the editor missed, by its state
// vector, as an editor that comes back does.
func (ed *editor) catchUp(s *server) {
	ed.t.Helper()
	vector, err := ed.doc.StateVector()
	require.NoError(ed.t, err)
	missing, err := document.Missing(s.e, s.state, vector)
	require.NoError(ed.t, err)
	ed.receive(missing)
}

func (ed *editor) text() string {
	ed.t.Helper()
	s, err := ed.doc.Text()
	require.NoError(ed.t, err)
	return s
}

func TestLive_TwoPeopleChangingOneParagraphAtOnceBothKeepTheirWork(t *testing.T) {
	const base = "# Plan\n\nThe launch is short.\n"
	s := newServer(t, document.NodePage, base)
	a, b := s.join(), s.join()

	// Both change the same words before either sees the other's.
	fromA := a.edit(document.Op{Retain: 22}, document.Op{Delete: 5}, document.Op{Insert: "long"})
	fromB := b.edit(document.Op{Retain: 27}, document.Op{Insert: " and clear"})
	_, err := document.Merge(base, a.text(), b.text())
	require.ErrorIs(t, err, document.ErrConflict, "control: merging the two whole texts by rebase conflicts")

	require.NoError(t, s.push(fromA))
	require.NoError(t, s.push(fromB))
	a.receive(fromB)
	b.receive(fromA)

	// Yjs orders two inserts at one place by their clients, so only
	// what each kept is fixed, not which comes first.
	assert.Contains(t, s.body, "long")
	assert.Contains(t, s.body, " and clear")
	assert.NotContains(t, s.body, "short")
	assert.Len(t, s.body, len(base)-len("short")+len("long")+len(" and clear"))
	assert.Equal(t, s.body, a.text())
	assert.Equal(t, s.body, b.text())
}

func TestLive_ABotWritingTheWholeTextWhileAPersonEditsKeepsBoth(t *testing.T) {
	const base = "# Notes\n\nfirst point\n"
	s := newServer(t, document.NodePage, base)
	person := s.join()

	// The person types and has not pushed yet when the bot writes the
	// whole text over the version it read.
	typed := person.edit(document.Op{Retain: 9}, document.Op{Insert: "Agenda: "})
	require.NoError(t, s.write(base, base+"second point from the bot\n"))
	botUpdate := s.state.Updates[len(s.state.Updates)-1]

	// The person's push lands on the bot's write, and each side then
	// holds the other's.
	require.NoError(t, s.push(typed))
	person.receive(botUpdate)

	want := "# Notes\n\nAgenda: first point\nsecond point from the bot\n"
	assert.Equal(t, want, s.body)
	assert.Equal(t, want, person.text())
}

func TestLive_ABotWritingOverAnOlderVersionIsMergedIntoWhatPeopleTypedSince(t *testing.T) {
	const base = "alpha\nbeta 🌱\ngamma\n"
	s := newServer(t, document.NodePage, base)
	person := s.join()

	// "alpha\nbeta 🌱\n" is 14 UTF-16 units: the emoji takes two.
	require.NoError(t, s.push(person.edit(document.Op{Retain: 14}, document.Op{Insert: "delta\n"})))
	require.NoError(t, s.write(base, "ALPHA\nbeta 🌱\ngamma\n"))
	person.catchUp(s)

	want := "ALPHA\nbeta 🌱\ndelta\ngamma\n"
	assert.Equal(t, want, s.body)
	assert.Equal(t, want, person.text())

	// A bot writing where a person typed since is still refused, as
	// before (ADR-0338 decision 3).
	err := s.write(base, "alpha\nbeta 🌱\nGAMMA\n")
	require.ErrorIs(t, err, document.ErrConflict)
}

func TestLive_AnEditorThatComesBackReceivesWhatItMissed(t *testing.T) {
	s := newServer(t, document.NodePage, "one\n")
	away := s.join()
	other := s.join()

	// While one editor is away, another pushes twice and a bot writes.
	require.NoError(t, s.push(other.edit(document.Op{Retain: 4}, document.Op{Insert: "two\n"})))
	require.NoError(t, s.push(other.edit(document.Op{Retain: 8}, document.Op{Insert: "three\n"})))
	require.NoError(t, s.write(s.body, s.body+"four\n"))
	// It typed offline too.
	offline := away.edit(document.Op{Insert: "zero\n"})

	away.catchUp(s)
	require.NoError(t, s.push(offline))

	want := "zero\none\ntwo\nthree\nfour\n"
	assert.Equal(t, want, s.body)
	assert.Equal(t, want, away.text())
	other.catchUp(s)
	assert.Equal(t, want, other.text())
}

func TestLive_RefusesAnUpdateThatDoesNotApplyOrLeavesABodyTheNodeMayNotKeep(t *testing.T) {
	t.Run("bytes Yjs cannot read", func(t *testing.T) {
		s := newServer(t, document.NodePage, "x")
		require.ErrorIs(t, s.push([]byte{0xff, 0xff, 0xff}), document.ErrLiveUpdate)
	})
	t.Run("an update built on edits the platform does not hold", func(t *testing.T) {
		s := newServer(t, document.NodePage, "x")
		ed := s.join()
		ed.edit(document.Op{Insert: "never pushed "})
		later := ed.edit(document.Op{Insert: "pushed "})
		require.ErrorIs(t, s.push(later), document.ErrLiveUpdate)
		assert.Equal(t, "x", s.body)
	})
	t.Run("a canvas that no longer reads", func(t *testing.T) {
		const canvas = "garam-canvas 1\n"
		s := newServer(t, document.NodeCanvas, canvas)
		ed := s.join()
		require.NoError(t, s.push(ed.edit(document.Op{Retain: 15}, document.Op{Insert: "# {\"id\":\"p1\",\"name\":\"One\"}\n"})),
			"control: a canvas that reads is taken")
		require.Error(t, s.push(ed.edit(document.Op{Delete: 6})))
	})
	t.Run("a file page, which is not edited live", func(t *testing.T) {
		s := newServer(t, document.NodeFile, "x")
		ed := s.join()
		require.ErrorIs(t, s.push(ed.edit(document.Op{Insert: "y"})), document.ErrNotLive)
	})
}

func TestTextUpdate_ChangesOnlyWhatDiffersSoAnEditElsewhereKeepsItsPlace(t *testing.T) {
	const base = "😀 head\nmiddle\ntail\n"
	s := newServer(t, document.NodePage, base)
	ed := s.join()
	// The editor types into the middle line while the whole text changes
	// at both ends.
	ed.edit(document.Op{Retain: 11}, document.Op{Insert: "-x-"})
	u, err := document.TextUpdate(s.e, document.NodePage, s.state, "😀 HEAD\nmiddle\nTAIL\n")
	require.NoError(t, err)
	ed.receive(u)
	assert.Equal(t, "😀 HEAD\nmid-x-dle\nTAIL\n", ed.text())

	none, err := document.TextUpdate(s.e, document.NodePage, s.state, base)
	require.NoError(t, err)
	assert.Nil(t, none, "the text it holds needs no update")
}

func TestFold_HoldsWhatTheStateAndItsUpdatesHold(t *testing.T) {
	s := newServer(t, document.NodePage, "a")
	ed := s.join()
	require.NoError(t, s.push(ed.edit(document.Op{Retain: 1}, document.Op{Insert: "b"})))
	folded, err := document.Fold(s.e, s.state)
	require.NoError(t, err)
	d, err := s.e.Open(folded)
	require.NoError(t, err)
	defer d.Close()
	body, err := d.Text()
	require.NoError(t, err)
	assert.Equal(t, "ab", body)
}
