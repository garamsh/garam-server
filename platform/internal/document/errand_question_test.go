package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func TestErrandQuestion_TakesTheAnswersOfItsKindAlone(t *testing.T) {
	first, second := 0, 1
	answers := map[string]document.ErrandAnswer{
		"let": {Press: document.ErrandLet}, "start over": {Press: document.ErrandStartOver}, "another press": {Press: "all"},
		"a button": {Button: &first}, "no such button": {Button: &second}, "words": {Words: "go on"}, "nothing": {},
		"two": {Press: document.ErrandLet, Words: "go on"},
	}
	for kind, takes := range map[document.ErrandAsk][]string{
		document.ErrandAsksQuestion: {"a button", "words"}, document.ErrandAsksRead: {"let", "words"},
		document.ErrandAsksReaders: {"let", "start over"}, document.ErrandAsksCopy: {"let", "words"}, document.ErrandHandedBack: {"words"},
	} {
		q := document.ErrandQuestion{Kind: kind}
		if kind == document.ErrandAsksQuestion {
			q.Asks.Buttons = []cowork.Button{{Label: "Yes", Kind: cowork.ButtonPrimary}}
		}
		var took []string
		for name, a := range answers {
			if err := q.Takes(a); err == nil {
				took = append(took, name)
			} else {
				require.ErrorIs(t, err, document.ErrErrandAnswer)
			}
		}
		assert.ElementsMatch(t, takes, took, kind)
	}
}

func TestErrandQuestion_HasWhatItsKindAsksFor(t *testing.T) {
	long := strings.Repeat("가", 2001)
	page := func(id string) []document.ErrandPage { return []document.ErrandPage{{Page: id}} }
	back := func(done, left, why string) document.ErrandQuestion {
		return document.ErrandQuestion{Kind: document.ErrandHandedBack, HandedBack: &document.ErrandHandBack{Done: done, Left: left, Why: why}}
	}
	text := cowork.Question{Text: "May I?"}
	for name, c := range map[string]struct {
		q    document.ErrandQuestion
		want bool
	}{
		"a question":              {document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: text}, true},
		"a question of nothing":   {document.ErrandQuestion{Kind: document.ErrandAsksQuestion}, false},
		"a page":                  {document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: text, Pages: page("p")}, true},
		"a page that is not one":  {document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: text, Pages: page("")}, false},
		"a page past its length":  {document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: text, Pages: page(strings.Repeat("p", 65))}, false},
		"a page and no words":     {document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: page("p")}, false},
		"a copy":                  {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Length: 1}, true},
		"a copy of no length":     {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Skill: "review"}, false},
		"a skill of two lines":    {document.ErrandQuestion{Kind: document.ErrandAsksCopy, Length: 1, Skill: "a\nb"}, false},
		"what is left":            {back("", "all of it", "no key"), true},
		"nothing left":            {back("half", "", "no key"), false},
		"no reason":               {back("half", "the rest", ""), false},
		"more than is taken":      {back(long, "the rest", "no key"), false},
		"garam's own":             {document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: page("p")}, false},
		"a kind nobody knows":     {document.ErrandQuestion{Kind: "all", Asks: text}, false},
		"what is left, of no one": {document.ErrandQuestion{Kind: document.ErrandHandedBack}, false},
	} {
		assert.Equal(t, c.want, c.q.Check() == nil, name)
	}
}

// TestErrandQuestion_ShowsItsOwnerSoMuchAndNoMore holds the size of what
// is kept, and that past it nothing is let.
func TestErrandQuestion_ShowsItsOwnerSoMuchAndNoMore(t *testing.T) {
	pages := func(n, readers int) document.ErrandQuestion {
		q := document.ErrandQuestion{Kind: document.ErrandAsksReaders}
		for range n {
			q.Pages = append(q.Pages, document.ErrandPage{Page: "p", Readers: make([]string, readers)})
		}
		return q
	}
	for name, c := range map[string]struct {
		q    document.ErrandQuestion
		many bool
	}{
		"as many as are shown": {pages(document.MaxErrandPages, document.MaxErrandReaders/document.MaxErrandPages), false},
		"a page more":          {pages(document.MaxErrandPages+1, 1), true},
		"a reader more":        {pages(1, document.MaxErrandReaders+1), true},
		"a reader more in all": {pages(2, document.MaxErrandReaders/2+1), true},
	} {
		got := c.q.Bound()
		assert.Equal(t, c.many, got.Many, name)
		assert.Len(t, got.Pages, min(len(c.q.Pages), document.MaxErrandPages), name)
		assert.Equal(t, c.many, got.Pages[0].Readers == nil, name)
		assert.Equal(t, c.many, got.Takes(document.ErrandAnswer{Press: document.ErrandLet}) != nil, name)
	}
}

// A new conversation gets round what was read and none of a task's own
// words.
func TestErrandQuestion_ATasksWordsPastWhatIsShownStopStartingOver(t *testing.T) {
	asked := func(task bool, readers ...string) document.ErrandQuestion {
		return document.ErrandQuestion{Kind: document.ErrandAsksReaders,
			Pages: []document.ErrandPage{{Page: "p", Task: task, Readers: readers}}}.Bound()
	}
	many := make([]string, document.MaxErrandReaders+1)
	assert.True(t, asked(true, many...).NoStartOver)
	assert.True(t, asked(true, document.ReadersUncountedWord).NoStartOver)
	assert.True(t, asked(true, many...).Pages[0].Task, "a long question keeps whose the entry is")
	assert.False(t, asked(true, "one").NoStartOver)
	assert.False(t, asked(false, many...).NoStartOver, "a page's readers are left behind")
}
