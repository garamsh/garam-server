package orgexport

import (
	"slices"
	"time"
)

// The kinds of the things of a task that can be left out.
const (
	KindTask         = "task"
	KindTaskMove     = "task_move"
	KindTaskQuestion = "task_question"
	KindTaskAnswer   = "task_answer"
	KindTaskComment  = "task_comment"
	KindTaskRun      = "task_run"
)

// Task is a task as the file has it. Programs read these names
// ([FormatVersion]).
type Task struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Status      string         `json:"status"`
	Due         string         `json:"due,omitempty"`
	Assignee    string         `json:"assignee,omitempty"`
	Accountable string         `json:"accountable,omitempty"`
	Next        string         `json:"next,omitempty"`
	RequestedBy string         `json:"requestedBy,omitempty"`
	Origin      string         `json:"origin,omitempty"`
	MadeAt      time.Time      `json:"madeAt"`
	MovedAt     time.Time      `json:"movedAt"`
	DoneAt      *time.Time     `json:"doneAt,omitempty"`
	Text        string         `json:"text"`
	Links       []string       `json:"links"`
	People      []string       `json:"people"`
	Readers     []string       `json:"readers"`
	Moves       []TaskMove     `json:"moves"`
	Questions   []TaskQuestion `json:"questions"`
	Comments    []TaskComment  `json:"comments"`
	Runs        []TaskRun      `json:"runs,omitempty"`
	// Document is the page of documents/ or trash/ that is the task, for
	// one kept as a page. Its comments are beside that page.
	Document string `json:"document,omitempty"`
}

// TaskMove is one thing that happened to a task. By is empty where garam
// did it.
type TaskMove struct {
	ID       string    `json:"id"`
	Move     string    `json:"move"`
	By       string    `json:"by,omitempty"`
	At       time.Time `json:"at"`
	Status   string    `json:"status,omitempty"`
	To       string    `json:"to,omitempty"`
	Note     string    `json:"note,omitempty"`
	Question string    `json:"question,omitempty"`
}

// TaskQuestion is a question asked in a task, with its answer where it
// has one.
type TaskQuestion struct {
	ID          string       `json:"id"`
	By          string       `json:"by"`
	At          time.Time    `json:"at"`
	Text        string       `json:"text"`
	Buttons     []TaskButton `json:"buttons,omitempty"`
	WithdrawnAt *time.Time   `json:"withdrawnAt,omitempty"`
	Answer      *TaskAnswer  `json:"answer,omitempty"`
}

// TaskButton is a button of a question.
type TaskButton struct {
	Label string `json:"label"`
	Kind  string `json:"kind,omitempty"`
	Note  string `json:"note,omitempty"`
}

// TaskAnswer is the answer to a question: the label of the button that
// was pressed, or words.
type TaskAnswer struct {
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Button string    `json:"button,omitempty"`
	Words  string    `json:"words,omitempty"`
}

// TaskComment is a comment on a task.
type TaskComment struct {
	ID       string     `json:"id"`
	By       string     `json:"by"`
	At       time.Time  `json:"at"`
	EditedAt *time.Time `json:"editedAt,omitempty"`
	Body     string     `json:"body"`
}

// TaskRun is what a bot did of a task it was given.
type TaskRun struct {
	Bot     string    `json:"bot"`
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Note    string    `json:"note,omitempty"`
}

// WriteTask writes t as a file of its own.
func WriteTask(w Writer, t Task) error {
	for _, list := range []*[]string{&t.Links, &t.People, &t.Readers} {
		*list = append([]string{}, *list...)
	}
	t.Moves = append([]TaskMove{}, t.Moves...)
	t.Questions = append([]TaskQuestion{}, t.Questions...)
	t.Comments = append([]TaskComment{}, t.Comments...)
	return WriteObject(w, FolderTasks+"/"+Name(t.Title, t.ID, ".json"), t)
}

// PassWhere leaves out of all what does not open, and names it as of
// kind.
func PassWhere[T any](w Writer, kind string, all []T, shut func(T) bool, id func(T) string) []T {
	return slices.DeleteFunc(all, func(v T) bool {
		if !shut(v) {
			return false
		}
		w.Pass(Item{Kind: kind, ID: id(v)})
		return true
	})
}
