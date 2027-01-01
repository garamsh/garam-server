package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// madeTasks keeps who asked a task to be made.
type madeTasks struct {
	task.Repository
	made []task.Actor
}

func (*madeTasks) Open(context.Context, grn.GRN) error { return nil }

func (m *madeTasks) Make(_ context.Context, _ grn.GRN, by task.Actor, _ task.Draft) (task.State, error) {
	m.made = append(m.made, by)
	return task.State{}, task.ErrNotFound
}

// make posts a task with a token of d's bot for scope, and answers who
// the store was asked by.
func (d delegatedRead) makeTask(t *testing.T, tasks *madeTasks, scope ...string) task.Actor {
	t.Helper()
	before := len(tasks.made)
	rec := d.send(t, http.MethodPost, d.f.path("/tasks"), `{"id":"`+uuid.NewString()+`","title":"Count"}`,
		d.issueFor(t, d.bot, scope...), d.proving)
	require.Len(t, tasks.made, before+1, rec.Body.String())
	return tasks.made[before]
}

func TestCreateTask_ABotBringsSomebodyInByItsScopeAndItsHourlyBound(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	tasks := &madeTasks{}
	// botCowork counts a registered bot's writes, and here holds no page.
	d.f.server.WithTasks(tasks).WithCowork(&botCowork{})
	d.f.allowed[permission{userGRNOf("member-sub"), org.ActionTaskWrite}] = true
	d.f.grants = d.f.probe

	quiet := d.makeTask(t, tasks, org.ActionTaskWrite)
	assert.Equal(t, task.Actor{ID: d.bot.String(), Bot: true, Owner: userGRNOf("member-sub").String()},
		task.Actor{ID: quiet.ID, Bot: quiet.Bot, Owner: quiet.Owner, Messages: quiet.Messages},
		"a token that is not for messages brings nobody in")

	by := d.makeTask(t, tasks, org.ActionTaskWrite, "iam:message.send")
	require.True(t, by.Messages)
	require.NotNil(t, by.Admit)
	first := uuid.NewString()
	require.NoError(t, by.Admit([]string{first}))
	for range 29 {
		require.NoError(t, by.Admit([]string{uuid.NewString()}))
	}
	require.NoError(t, by.Admit([]string{first}), "one counted already is not counted again")
	assert.Error(t, by.Admit([]string{uuid.NewString()}), "the thirty-first in an hour")
}

func (*madeTasks) ErrandBots(context.Context, grn.GRN, []string) (map[string]task.ErrandBot, error) {
	return nil, nil
}
