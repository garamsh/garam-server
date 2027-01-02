package document

import (
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

// What an errand's bot asks its owner, and the owner's answer (ADR-0395
// decision 15). Asking ends the run and is no move of the task.

// The limits of what an errand's bot asks.
const (
	maxPageIDRunes = 64
	maxSkillRunes  = 128
)

var (
	// ErrErrandAsk is a question past its limits.
	ErrErrandAsk = errorx.New(errorx.KindInvalidArgument, "a question for the bot's owner has what its kind asks for: "+
		"a text of 1 to 200 characters and at most 6 buttons, the ID of a page, the length of a copy, "+
		"or what is left and why, each of 1 to 2000 characters")
	// ErrErrandAnswer is an answer the question does not take.
	ErrErrandAnswer = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.errand_answer",
		"the question does not take that answer", nil)
	ErrUnknownErrandQuestion = errorx.New(errorx.KindNotFound, "the errand has no such question")
)

// ErrandAsk is what kind of thing an errand's owner is asked.
type ErrandAsk string

// What an errand's owner is asked. ErrandAsksReaders is garam's own
// question, and every other the bot's or its PC's.
const (
	ErrandAsksQuestion ErrandAsk = "question"
	ErrandAsksRead     ErrandAsk = "read"
	ErrandAsksReaders  ErrandAsk = "readers"
	ErrandAsksCopy     ErrandAsk = "copy"
	ErrandHandedBack   ErrandAsk = "handed_back"
)

// Whom a page's readers are beside those a GRN names.
const (
	ReadersOrg  = "organization"
	ReadersLink = "link"
	// readersUncounted are readers nobody was asked about, each by name.
	// No owner lets a page be told to them.
	readersUncounted = "uncounted"
)

// How much one question shows its owner: pages, and names in all.
const (
	MaxErrandPages   = 100
	MaxErrandReaders = 200
)

// ErrandPage is a page a question is about, and who would come to read
// what is copied from it: a GRN, ReadersOrg or ReadersLink each.
type ErrandPage struct {
	Page    string
	Readers []string
	// Task is that the entry is of a task's own words, and Page the
	// task's ID, which may be a page's too.
	Task bool
}

// ErrandHandBack is what a bot did, what is left and why.
type ErrandHandBack struct{ Done, Left, Why string }

// ErrandQuestion is what an errand's owner is asked, as it was then.
type ErrandQuestion struct {
	// NoStartOver is that a new conversation would be refused the same.
	NoStartOver bool
	ID          string
	Kind        ErrandAsk
	Asks        cowork.Question
	// Context is what the one asked needs to know, which a task's errand
	// keeps and a document's has no place for.
	Context string
	Pages   []ErrandPage
	// Skill is the skill that is copied, empty for the bot's
	// instructions, and Length how many characters are.
	Skill      string
	Length     int
	HandedBack *ErrandHandBack
	// Conversation is the one the bot asked in.
	Conversation int
	// Many is whether the pages or their readers are more than the owner
	// is shown, or the readers are not known. They are not named then,
	// and nobody lets what they do not see.
	Many   bool
	At     time.Time
	Answer *ErrandAnswer
}

// Bound answers q as it is kept: the first of its pages, and their
// readers where they are few enough to name.
func (q ErrandQuestion) Bound() ErrandQuestion {
	names := 0
	for _, p := range q.Pages {
		names += len(p.Readers)
		q.Many = q.Many || slices.Contains(p.Readers, readersUncounted)
		// A task's words are there in every conversation, so beginning
		// anew gets round none of their readers.
		q.NoStartOver = q.NoStartOver || p.Task &&
			(len(p.Readers) > MaxErrandReaders || slices.Contains(p.Readers, readersUncounted))
	}
	if q.Many = q.Many || names > MaxErrandReaders || len(q.Pages) > MaxErrandPages; !q.Many {
		return q
	}
	pages := make([]ErrandPage, 0, min(len(q.Pages), MaxErrandPages))
	for _, p := range q.Pages[:cap(pages)] {
		pages = append(pages, ErrandPage{Page: p.Page, Task: p.Task})
	}
	q.Pages = pages
	return q
}

// Check refuses a question without what its kind asks for.
func (q ErrandQuestion) Check() error {
	switch q.Kind {
	case ErrandAsksQuestion:
		return q.Asks.Check()
	case ErrandAsksRead:
		if q.Asks.Check() != nil || len(q.Asks.Buttons) > 0 || len(q.Pages) != 1 || !plainName(q.Pages[0].Page, 1, maxPageIDRunes) {
			return ErrErrandAsk
		}
	case ErrandAsksCopy:
		if q.Length < 1 || !plainName(q.Skill, 0, maxSkillRunes) {
			return ErrErrandAsk
		}
	case ErrandHandedBack:
		b := q.HandedBack
		if b == nil || !told(b.Left) || !told(b.Why) || b.Done != "" && !told(b.Done) {
			return ErrErrandAsk
		}
	default:
		return ErrErrandAsk
	}
	return nil
}

// plainName reports whether s is one line of least to most characters.
func plainName(s string, least, most int) bool {
	n := utf8.RuneCountInString(s)
	return utf8.ValidString(s) && n >= least && n <= most && !slices.ContainsFunc([]rune(s), unicode.IsControl)
}

// told reports whether s is a text as long as an answer in words is.
func told(s string) bool { return cowork.Question{}.CheckAnswer(nil, s) == nil }

// ErrandPress is a button of garam's own.
type ErrandPress string

// The buttons of garam's own: the bot does what it asked, or begins a
// new conversation, which has read nothing.
const (
	ErrandLet       ErrandPress = "let"
	ErrandStartOver ErrandPress = "start_over"
)

// ErrandAnswer is the owner's one answer: a button of garam's, one of
// the bot's by its place, or words.
type ErrandAnswer struct {
	Press  ErrandPress
	Button *int
	Words  string
	At     time.Time
}

// Takes refuses an answer that is not one q takes.
func (q ErrandQuestion) Takes(a ErrandAnswer) error {
	if a.Press == "" {
		if q.Kind == ErrandAsksReaders || q.Asks.CheckAnswer(a.Button, a.Words) != nil {
			return ErrErrandAnswer
		}
		return nil
	}
	lets := !q.Many && (q.Kind == ErrandAsksRead || q.Kind == ErrandAsksReaders || q.Kind == ErrandAsksCopy)
	if a.Button != nil || a.Words != "" ||
		(a.Press != ErrandLet || !lets) && (a.Press != ErrandStartOver || q.Kind != ErrandAsksReaders) {
		return ErrErrandAnswer
	}
	return nil
}
