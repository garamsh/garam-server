package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// Whoever reads a task is told a run a bot is at before one that is
// starting, and that before what waits for the bot the task is with.
func TestTaskRoutes_SaysHowTheBotsStartOnATaskStands(t *testing.T) {
	const bot = "grn:platform:acme:bot/reviewer"
	id := uuid.NewString()
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	later, until := at.Add(time.Minute), at.Add(time.Hour)
	running := botrun.Start{Task: id, Running: true, Since: later}
	starting := botrun.Start{Task: id, Starting: true, Since: later}
	waits := botrun.Start{Task: id, Bot: bot, Since: at}
	busy, limited := waits, waits
	busy.Busy = true
	limited.Busy, limited.Until = true, until
	reason := func(s string) *string { return &s }

	for name, c := range map[string]struct {
		starts []botrun.Start
		done   bool
		errand bool
		want   *apigen.BotStart
	}{
		"nothing": {},
		"at work": {
			starts: []botrun.Start{waits, starting, running},
			want:   &apigen.BotStart{State: apigen.BotStartRunning, Since: &later},
		},
		"the run that has gone on longest": {
			starts: []botrun.Start{running, {Task: id, Running: true, Since: at}, {Task: id, Running: true, Since: until}},
			want:   &apigen.BotStart{State: apigen.BotStartRunning, Since: &at},
		},
		"handed out and not begun": {
			starts: []botrun.Start{waits, starting},
			want:   &apigen.BotStart{State: apigen.BotStartWaiting, Reason: reason("starting"), Since: &later},
		},
		"behind other work": {
			starts: []botrun.Start{busy},
			want:   &apigen.BotStart{State: apigen.BotStartWaiting, Reason: reason("turn"), Since: &at},
		},
		"at a limit": {
			starts: []botrun.Start{limited},
			want:   &apigen.BotStart{State: apigen.BotStartWaiting, Reason: reason("limit"), Since: &at, Until: &until},
		},
		"held by what is not everybody's to know": {
			starts: []botrun.Start{waits},
			want:   &apigen.BotStart{State: apigen.BotStartWaiting, Since: &at},
		},
		"what waits for a bot the task is not with": {
			starts: []botrun.Start{{Task: id, Bot: "grn:platform:acme:bot/other", Since: at}},
		},
		"a task a personal bot was picked for": {starts: []botrun.Start{running}, errand: true},
		"what waits of a task that is done":    {starts: []botrun.Start{limited}, done: true},
		"at work on a task that is done": {
			starts: []botrun.Start{running}, done: true,
			want: &apigen.BotStart{State: apigen.BotStartRunning, Since: &later},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRegistrationFixture(t)
			owner := userGRNOf("member-sub")
			tasks := &heardTasks{state: task.State{Record: task.Record{ID: id, Head: task.Head{Task: rules.Task{
				Status: rules.StatusPlanned, Assignee: bot, RequestedBy: owner.String(),
			}}}}}
			if c.done {
				tasks.state.DoneAt = &at
			}
			if c.errand {
				tasks.state.Errand = &task.Errand{ID: uuid.NewString(), Bot: bot, Owner: owner.String()}
			}
			f.server.WithTasks(tasks).WithCowork(&botCowork{}).WithBotRuns(&heldRuns{starts: c.starts})
			f.allowed[permission{owner, org.ActionTaskRead}] = true

			rec := f.do(t, http.MethodGet, f.path("/tasks/"+id), "", f.member)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, c.want, decodeBody[apigen.Task](t, rec).Start)
		})
	}
}
