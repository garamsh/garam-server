package chat

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/grn"
)

// The columns a work's sealed values are bound to (ADR-0418 decision 2),
// which the store that writes them and the resealing name alike.
const (
	ColumnWorkName   = "bot_chat_works.name"
	ColumnStepWords  = "bot_chat_steps.words"
	ColumnStepOutput = "bot_chat_steps.output"
)

// The sizes of a work, which the bot's process keeps by the same rule
// (bot ADR-0117 decision 5). A report past one is cut, not refused.
const (
	// StepOutputBytes is the most of one step's output kept.
	StepOutputBytes = 32 << 10
	// WorkOutputBytes is the most output a work keeps: past it the
	// oldest ended steps lose theirs.
	WorkOutputBytes = 256 << 10
	// WorkSteps is the most steps a work keeps: past it the oldest ended
	// go.
	WorkSteps = 200

	workNameRunes = 60
	labelRunes    = 120
	subjectRunes  = 200
	commandBytes  = 2 << 10
	stepToolBytes = 128
	stepKindRunes = 32
	// OutputKept is how long a step's output is kept after garam last
	// took it.
	OutputKept = 7 * 24 * time.Hour
	// OutputSweep is how often the output past that is removed.
	OutputSweep = time.Hour
	// OutputForgetBatch is how many steps' output one statement of the
	// removal takes, so none holds many rows at once.
	OutputForgetBatch = 500
)

// StepState is how a step stands.
type StepState string

// The states of a step.
const (
	StepRunning   StepState = "running"
	StepDone      StepState = "done"
	StepFailed    StepState = "failed"
	StepCancelled StepState = "cancelled"
)

// StepWords is every word a step says of itself, sealed as one value.
type StepWords struct {
	Kind    string `json:"kind,omitempty"`
	Server  bool   `json:"server,omitempty"`
	Name    string `json:"name,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Label   string `json:"label,omitempty"`
	Title   string `json:"title,omitempty"`
	Subject string `json:"subject,omitempty"`
	Command string `json:"command,omitempty"`
}

// OutputCut says that the middle of an output was left out: where, and
// the size the output had, in bytes.
type OutputCut struct {
	At    int
	Bytes int64
}

// Step is one tool call of a work.
type Step struct {
	ID     string
	Parent string
	State  StepState
	// StartedAt and EndedAt are by garam's clock, onto which whoever
	// takes a report moves what the bot's process told.
	StartedAt time.Time
	EndedAt   *time.Time
	Words     StepWords
	// Output is the step's output, nil where there is none: in a report,
	// where it names none and what is kept stands.
	Output *string
	Cut    *OutputCut
	// Withheld is that the process does not send the output.
	Withheld bool
	ExitCode *int
}

// Progress is how many are done of how many.
type Progress struct{ Done, Count int }

// WorkReport is what changed of a turn's work since the last report. A
// member left nil stands as it is kept.
type WorkReport struct {
	// Claim is what the turn was handed out under.
	Claim    string
	Name     *string
	Progress *Progress
	// NewsAt is when the engine last sent anything.
	NewsAt *time.Time
	Failed *bool
	Steps  []Step
}

// Work is what a bot does for a turn. Its words are empty where the
// organization's key cannot be had.
type Work struct {
	Name      string
	StartedAt time.Time
	// EndedAt is when the turn ended, nil while it is open.
	EndedAt  *time.Time
	NewsAt   *time.Time
	Progress *Progress
	Failed   bool
	// StepCount counts every step reported, those no longer kept among
	// them.
	StepCount int
	// Steps are those kept, in the order they were first reported.
	Steps []Step
}

// Works keeps the works of chat turns.
type Works interface {
	// ReportWork keeps what r says of the work of the bot's turn, cut to
	// its sizes, or answers ErrNoTurn for a turn that is not the bot's
	// and ErrStaleTurn where it was handed out again since.
	ReportWork(ctx context.Context, bot grn.GRN, turn string, r WorkReport) error
	// Work answers the work, under its present hand-out, of a turn person
	// gave a bot in org, or ErrNoTurn where they gave none such. It checks
	// no right to chat with the bot.
	Work(ctx context.Context, org, person grn.GRN, turn string) (Work, error)
}

// Outputs removes the output that was kept its time.
type Outputs interface {
	// ForgetOutputs removes the output of every step garam took more
	// than OutputKept ago.
	ForgetOutputs(ctx context.Context) error
}

// SweepOutputs removes old output every until ctx is done. A failure is
// handed to warn and the sweep goes on.
func SweepOutputs(ctx context.Context, o Outputs, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := o.ForgetOutputs(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Sized answers r with every word and output cut to what is kept, and
// its name as [workName] has it.
func (r WorkReport) Sized() WorkReport {
	if r.Name != nil {
		if name := workName(*r.Name); name != "" {
			r.Name = &name
		} else {
			r.Name = nil
		}
	}
	steps := make([]Step, len(r.Steps))
	for i, s := range r.Steps {
		w := s.Words
		s.Words = StepWords{
			Kind: cutRunes(w.Kind, stepKindRunes), Server: w.Server,
			Name: cutBytes(w.Name, stepToolBytes), Tool: cutBytes(w.Tool, stepToolBytes),
			Label: cutRunes(w.Label, labelRunes), Title: cutRunes(w.Title, labelRunes),
			Subject: cutRunes(w.Subject, subjectRunes), Command: cutBytes(w.Command, commandBytes),
		}
		switch {
		case s.Withheld:
			s.Output, s.Cut = nil, nil
		case s.Output != nil && len(*s.Output) > StepOutputBytes:
			out, cut := cutOutput(*s.Output, s.Cut)
			s.Output, s.Cut = &out, &cut
		}
		steps[i] = s
	}
	r.Steps = steps
	return r
}

// workName is s as a work's name is kept: one line of the characters
// that draw something, cut to its length.
func workName(s string) string {
	drawn := strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) {
			return ' '
		}
		if !draws(c) {
			return -1
		}
		return c
	}, s)
	return cutRunes(strings.Join(strings.Fields(drawn), " "), workNameRunes)
}

// draws reports whether c shows something: it leaves out the controls,
// formats, separators, private and unassigned code points, the
// variation selectors and the fillers drawn as a blank.
func draws(c rune) bool {
	return unicode.In(c, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Zs) &&
		!unicode.In(c, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) &&
		c != '\u2800'
}

// cutRunes is the beginning of s of at most n characters.
func cutRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// cutBytes is the beginning of s of at most n bytes, ending between
// characters.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutOutput keeps the beginning and the end of s, which is over
// StepOutputBytes. before is the cut the process made, whose size the
// whole had.
func cutOutput(s string, before *OutputCut) (string, OutputCut) {
	head := cutBytes(s, StepOutputBytes/2)
	from := len(s) - StepOutputBytes/2
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	cut := OutputCut{At: len(head), Bytes: int64(len(s))}
	if before != nil {
		cut.Bytes = max(cut.Bytes, before.Bytes)
	}
	return head + s[from:], cut
}
