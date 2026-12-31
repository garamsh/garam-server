package task

import (
	"slices"

	rules "github.com/garamsh/garam/lib/task"
)

// Told are who has a row of their Inbox for the move c makes by by: who
// is given the task or asked of it, whose question is answered, whose
// task is reopened, and on a
// return or a finish whom it goes back to. Every other move makes no
// row, and nobody has one for what they did (ADR-0467 decision 12).
func (s State) Told(by Actor, c Change) []string {
	if c.Move == nil {
		return nil
	}
	now := c.Head
	switch c.Move.Kind {
	case MoveKind(rules.MoveAssign):
		return others(by, c.Move.To)
	case MoveKind(rules.MoveReopen):
		return others(by, now.Assignee)
	case MoveKind(rules.MoveAsk):
		return others(by, c.Addressee)
	case MovedAnswer:
		q, err := s.question(c.Move.Question)
		if err != nil {
			return nil
		}
		return others(by, q.By)
	case MoveKind(rules.MoveReturn):
		return others(by, now.Next, now.Accountable)
	case MoveKind(rules.MoveFinish):
		return others(by, now.RequestedBy, now.Accountable)
	default:
		return nil
	}
}

// ToldOfComment are who has a row for a comment by writes: every party
// of the task and whoever it mentions.
func (s State) ToldOfComment(by Actor, body string) []string {
	return others(by, append(s.Head.Parties(), rules.Mentions(body)...)...)
}

// ToldOfChange are who may gain a row as by changes a comment to body:
// whoever it mentions now.
func ToldOfChange(by Actor, body string) []string {
	return others(by, rules.Mentions(body)...)
}

// others are whom, each once, without the writer and the empty names.
func others(by Actor, whom ...string) []string {
	var out []string
	for _, who := range whom {
		if who != "" && who != by.ID && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	return out
}
