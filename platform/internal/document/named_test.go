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

func TestApplyEdits_AnEditThatWritesNothingNamesNothing(t *testing.T) {
	s := newServer(t, document.NodePage, "one")
	e := edits(replace("first", "one", "one"))
	e.Named = []string{fromMail}

	s.apply(nil, e)

	assert.Equal(t, "one", s.body)
}
