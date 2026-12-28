package task

import (
	"slices"

	rules "github.com/garamsh/garam/lib/task"
)

// CheckComment refuses what by may not say of the task: what is no
// comment, a mention of somebody who is not in it, and from a bot that
// may not message people, a mention of somebody it does not name as a
// party.
func (s State) CheckComment(by Actor, body string) error {
	if err := rules.CheckComment(body, func(who string) bool { return slices.Contains(s.People, who) }); err != nil {
		return err
	}
	parties := s.Head.Parties()
	for _, who := range rules.Mentions(body) {
		if err := by.mayBring(who, parties); err != nil {
			return err
		}
	}
	return nil
}
