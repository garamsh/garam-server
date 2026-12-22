package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// TestCommentPlace_OnACopyIsCarriedByEachWriteOfItsBody holds a copy's
// place, which offsets alone hold: carried by what a write keeps, found
// again by its words where they moved, and lost where they are gone.
func TestCommentPlace_OnACopyIsCarriedByEachWriteOfItsBody(t *testing.T) {
	const was = "봄 🌸 small boat\nthe end\n"
	at := 5
	held, err := document.CopyBody(was).Pin(document.PlaceDraft{Quote: cowork.Quote{Text: "small boat"}, At: &at}, nil)
	require.NoError(t, err)
	assert.Equal(t, &cowork.Span{Start: 5, End: 15}, held.Span)
	assert.Nil(t, held.Ends)
	for to, want := range map[string]string{
		"봄 🌸🌸 small boat\nthe end\n":      "small boat",
		"봄 🌸 small red boat\nthe end\n":   "small red boat",
		"the end\n봄 🌸 small boat\n":       "small boat",
		"nothing of it\n":                 "",
		"small boat\nsmall boat\nthe end": "small boat",
	} {
		now, _, err := document.CopyBody(to).Hold([]document.Place{document.CarryPlace(held, document.KeptRuns(was, to))})
		require.NoError(t, err)
		require.Len(t, now, 1)
		assert.Equal(t, "small boat", now[0].Quote)
		if want == "" {
			assert.Nil(t, now[0].Span, to)
			continue
		}
		if assert.NotNil(t, now[0].Span, to) {
			assert.Equal(t, want, cut(to, *now[0].Span))
		}
	}
}

// cut is what of text stands at s, in UTF-16 code units.
func cut(text string, s cowork.Span) string {
	var out []rune
	at := 0
	for _, r := range text {
		if at >= s.Start && at < s.End {
			out = append(out, r)
		}
		if at++; r > 0xffff {
			at++
		}
	}
	return string(out)
}

func TestNewMentions_AreOfOthersAndNotThereBefore(t *testing.T) {
	const a, b, me = "grn:root/iam/user/a", "grn:acme/iam/bot/b", "grn:root/iam/user/me"
	mention := func(who string) string { return "[@x](person:" + who + ") " }
	assert.Equal(t, []string{b}, document.NewMentions(me, mention(a), mention(b)+mention(a)+mention(b)+mention(me)))
	assert.Empty(t, document.NewMentions(me, "", "no one"))
}

func TestCommentDraftAndChange_AreChecked(t *testing.T) {
	yes, body := true, "x"
	assert.NoError(t, document.CommentDraft{Body: "x"}.Valid())
	assert.ErrorIs(t, document.CommentDraft{Body: " \n"}.Valid(), cowork.ErrComment)
	assert.ErrorIs(t, document.CommentDraft{Body: "x", Thread: "t", Place: &document.PlaceDraft{}}.Valid(), cowork.ErrPlace)
	assert.NoError(t, document.CommentChange{Resolved: &yes}.Valid())
	assert.NoError(t, document.CommentChange{Body: &body}.Valid())
	assert.ErrorIs(t, document.CommentChange{}.Valid(), document.ErrCommentChange)
	assert.ErrorIs(t, document.CommentChange{Body: &body, Resolved: &yes}.Valid(), document.ErrCommentChange)
}
