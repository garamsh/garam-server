package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
)

const (
	fromMail  = "Content from Mail (https://mail.example)"
	fromNotes = "Content from Notes (https://notes.example)"
)

func TestWithLines_AddsAtTheEndWhatTheTextDoesNotHold(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"", fromMail + "\n\n" + fromNotes},
		{"read\n", "read\n\n" + fromMail + "\n\n" + fromNotes},
		{"read\n\n " + fromMail + " \r\nmore", "read\n\n " + fromMail + " \r\nmore\n\n" + fromNotes},
		{fromNotes + "\n" + fromMail, fromNotes + "\n" + fromMail},
	} {
		assert.Equal(t, c.want, document.WithLines(c.text, []string{fromMail, fromNotes}), "%q", c.text)
	}
}

func TestApplyEdits_APageEditedHoldsTheNamedLinesOnceAtItsEnd(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo")
	named := func(b ...document.BlockEdit) document.PageEdit {
		e := edits(b...)
		e.Named = []string{fromMail, fromNotes}
		return e
	}

	// The second edit is placed by the blocks the first one left.
	first := s.apply(nil, named(replace("first", "one", "ONE")), named(put(s.ids()["two"], "three")))

	for _, a := range first.Answers {
		assert.True(t, a.Applied())
	}
	assert.Equal(t, "ONE\ntwo\nthree\n\n"+fromMail+"\n\n"+fromNotes, s.body)
	s.apply(nil, named(replace("first", "ONE", "1")))
	assert.Equal(t, 1, strings.Count(s.body, fromMail), s.body)
	assert.True(t, strings.HasPrefix(s.body, "1\ntwo\nthree\n"), s.body)
}

// An edit whose named lines the page has no room for is refused by
// itself: the others written with it are made.
func TestApplyEdits_APageWithNoRoomForANamedLineRefusesThatEditAlone(t *testing.T) {
	lines := []string{"one", "two"}
	for range 130 {
		lines = append(lines, strings.Repeat("x", 999))
	}
	s := newServer(t, document.NodePage, strings.Join(lines, "\n"))
	room := document.MaxContentBytes - len(s.body)
	long := edits(replace("first", "one", strings.Repeat("y", room-10)))
	long.Named = []string{fromMail}

	out := s.apply(nil, long, edits(put(s.ids()["two"], "three")))

	assert.Error(t, out.Answers[0].Err)
	assert.True(t, out.Answers[1].Applied())
	assert.NotContains(t, s.body, "yy")
	assert.NotContains(t, s.body, fromMail)
	assert.Contains(t, s.body, "two\nthree\n")
}

func TestApplyEdits_AnEditThatWritesNothingNamesNothing(t *testing.T) {
	s := newServer(t, document.NodePage, "one")
	e := edits(replace("first", "one", "one"))
	e.Named = []string{fromMail}

	s.apply(nil, e)

	assert.Equal(t, "one", s.body)
}
