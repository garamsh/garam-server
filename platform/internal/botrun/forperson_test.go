package botrun_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/grn"
)

func TestKind_ForPersonIsWorkAPersonAskedFor(t *testing.T) {
	person, bot := grn.New(grn.RootOwner, "user", "p"), grn.New("acme", "bot", "b")
	for name, c := range map[string]struct {
		kind     botrun.Kind
		byPerson bool
		askers   []grn.GRN
		want     bool
	}{
		"a person's turn":          {botrun.KindChat, false, []grn.GRN{person}, true},
		"a bot's turn":             {botrun.KindChat, false, []grn.GRN{bot}, false},
		"a turn of both":           {botrun.KindChat, false, []grn.GRN{person, bot}, false},
		"a turn nobody is kept of": {botrun.KindChat, false, nil, false},
		"a person's task":          {botrun.KindGiven, false, []grn.GRN{person}, true},
		"a bot's task":             {botrun.KindGiven, false, []grn.GRN{bot}, false},
		"the owner's message":      {botrun.KindOwner, true, nil, true},
		"the owner's by a program": {botrun.KindOwner, false, nil, false},
		"an automation":            {botrun.KindAutomation, true, []grn.GRN{person}, false},
		"a wait":                   {botrun.KindWait, true, []grn.GRN{person}, false},
		"a kind added later":       {"another", true, []grn.GRN{person}, false},
	} {
		assert.Equal(t, c.want, c.kind.ForPerson(c.byPerson, c.askers), name)
	}
}
