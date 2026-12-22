package document_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

func ref(s string) *string { return &s }

func replace(id, was, text string) document.BlockEdit {
	return document.BlockEdit{Block: id, Was: &was, Text: &text}
}

func put(after, text string) document.BlockEdit {
	return document.BlockEdit{After: after, Text: &text}
}

func remove(id, was string) document.BlockEdit {
	return document.BlockEdit{Block: id, Was: &was}
}

func edits(b ...document.BlockEdit) document.PageEdit { return document.PageEdit{Blocks: b} }

func (s *server) apply(others []document.WritingMark, e ...document.PageEdit) document.Edited {
	s.t.Helper()
	out, err := document.ApplyEdits(s.e, s.state, others, e)
	require.NoError(s.t, err)
	if out.Update != nil {
		s.keep(out.Update, out.Body)
	}
	return out
}

func TestApplyEdits_ChangesBlocksByIDBesideWhatAPersonIsWriting(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo\nthree\nfour")
	id := s.ids()
	person := s.join()
	unsent := person.edit(document.Op{Retain: 3}, document.Op{Insert: " and more"})

	out := s.apply(nil, edits(replace(id["two"], "two", "TWO"), put(id["two"], "between"), remove(id["three"], "three"), put("", "top")))
	require.True(t, out.Answers[0].Applied(), "%+v", out.Answers)
	assert.Equal(t, "top\none\nTWO\nbetween\nfour", s.body)
	now := s.ids()
	assert.Equal(t, id["two"], now["TWO"])
	assert.Equal(t, id["four"], now["four"])
	assert.ElementsMatch(t, []string{document.FirstBlock, now["one"], now["TWO"], now["between"]}, out.Blocks,
		"the blocks written, the new ones among them")

	person.receive(out.Update)
	assert.Equal(t, "top\none and more\nTWO\nbetween\nfour", person.text(), "what the person had not sent stands")
	require.NoError(t, s.push(unsent))
	assert.Equal(t, person.text(), s.body)
}

func TestApplyEdits_ABlockThatSaysSomethingElseIsReadAgain(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo\nthree")
	id := s.ids()
	out := s.apply(nil,
		edits(replace(id["two"], "stale", "TWO"), replace(id["three"], "three", "THREE")),
		edits(put("9:9", "x")),
		edits(replace(id["three"], "three", "3")))
	assert.Equal(t, document.RetryChanged, out.Answers[0].Reason)
	assert.Equal(t, []string{id["two"]}, out.Answers[0].Blocks)
	assert.Equal(t, []string{"9:9"}, out.Answers[1].Blocks, "a block that is gone")
	assert.True(t, out.Answers[2].Applied(), "an edit written with one refused stands")
	assert.Equal(t, "one\ntwo\n3", s.body, "a refused edit changes nothing at all")
}

func TestApplyEdits_ABlockAnotherBotIsWritingIsRetriedWhenItsMarkEnds(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo\nthree")
	id := s.ids()
	soon, later := time.Now().Add(time.Minute), time.Now().Add(2*time.Minute)
	others := []document.WritingMark{
		{By: "b1", Blocks: []string{id["two"]}, Until: soon}, {By: "b2", Blocks: []string{document.FirstBlock}, Until: later},
	}
	out := s.apply(others,
		edits(replace(id["two"], "two", "TWO"), put("", "top")),
		edits(replace(id["three"], "three", "THREE")))
	assert.Equal(t, document.RetryWriting, out.Answers[0].Reason)
	assert.ElementsMatch(t, []string{id["two"], document.FirstBlock}, out.Answers[0].Blocks)
	assert.True(t, out.Answers[0].RetryAt.Equal(later), "when the last of the marks ends")
	assert.True(t, out.Answers[1].Applied(), "a block nobody marked is written")
	assert.Equal(t, "one\ntwo\nTHREE", s.body)
}

func TestApplyEdits_EditsWrittenTogetherAreOneUpdate(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo")
	id := s.ids()
	out := s.apply(nil, edits(replace("first", "one", "ONE")), edits(replace("first", "ONE", "1")), edits(put(id["two"], "three")))
	for _, a := range out.Answers {
		assert.True(t, a.Applied())
	}
	assert.Equal(t, int64(1), s.state.Revision)
	assert.Equal(t, "1\ntwo\nthree", s.body)
}

func TestPageEdit_RefusesWhatIsNotWellFormed(t *testing.T) {
	long := strings.Repeat("가", document.MaxEditTextRunes)
	assert.NoError(t, edits(put("", long)).Check())
	many := make([]document.BlockEdit, document.MaxEditBlocks+1)
	for i := range many {
		many[i] = put("", "x")
	}
	for name, e := range map[string]document.PageEdit{
		"no block":              edits(),
		"too many":              edits(many...),
		"two lines":             edits(put("", "a\nb")),
		"a carriage return":     edits(put("", "a\rb")),
		"too long":              edits(put("", long+"가")),
		"a block without was":   edits(document.BlockEdit{Block: "1:1", Text: ref("x")}),
		"a block after another": edits(document.BlockEdit{Block: "1:1", After: "1:2", Was: ref("x"), Text: ref("y")}),
		"a block twice":         edits(remove("1:1", "x"), replace("1:1", "x", "y")),
		"a new block without":   edits(document.BlockEdit{After: "1:1"}),
		"a new block with was":  edits(document.BlockEdit{After: "1:1", Was: ref("x"), Text: ref("y")}),
	} {
		assert.ErrorIs(t, e.Check(), document.ErrEdit, name)
	}
}

func TestNote_IsAtMostTwoHundredCharacters(t *testing.T) {
	got, err := document.Note("  why  ")
	require.NoError(t, err)
	assert.Equal(t, "why", got)
	_, err = document.Note(strings.Repeat("가", document.MaxChangeNoteRunes))
	assert.NoError(t, err)
	_, err = document.Note(strings.Repeat("가", document.MaxChangeNoteRunes+1))
	assert.ErrorIs(t, err, document.ErrNote)
}
