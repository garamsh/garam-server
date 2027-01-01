package task

import (
	"testing"

	"github.com/stretchr/testify/assert"

	rules "github.com/garamsh/garam/lib/task"
)

func TestSaid(t *testing.T) {
	const bot, giver = "grn:acme/iam/bot/parcels", "grn:root/iam/user/ada"
	by := func(who, text string) Asked { return Asked{By: who, Question: rules.Question{Text: text}} }
	for name, c := range map[string]struct {
		status rules.Status
		asked  []Asked
		want   string
	}{
		"waits with its last question":    {rules.StatusReview, []Asked{by(bot, "One?"), by(bot, "Two?")}, "Two?"},
		"waits, and the giver asked last": {rules.StatusReview, []Asked{by(bot, "One?"), by(giver, "When?")}, "One?"},
		"waits with no question":          {rules.StatusReview, []Asked{by(giver, "When?")}, "the note"},
		"was done with a question open":   {rules.StatusDone, []Asked{by(bot, "One?")}, "the note"},
	} {
		t.Run(name, func(t *testing.T) {
			s := State{Last: Moved{Note: "the note"}, Questions: c.asked}
			s.Head.Status, s.Head.Assignee = c.status, bot
			said, _ := s.Said()
			assert.Equal(t, c.want, said)
		})
	}
}
