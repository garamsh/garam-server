package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// heardTasks keeps which writes reached the store and by whom, and
// answers state to a read.
type heardTasks struct {
	task.Repository
	wrote []string
	by    []task.Actor
	state task.State
}

func (h *heardTasks) heard(what string, by task.Actor) {
	h.wrote, h.by = append(h.wrote, what), append(h.by, by)
}

func (*heardTasks) Open(context.Context, grn.GRN) error { return nil }

func (h *heardTasks) Read(_ context.Context, _ grn.GRN, _, _ string) (task.State, error) {
	return h.state, nil
}

func (h *heardTasks) Make(_ context.Context, _ grn.GRN, by task.Actor, _ task.Draft) (task.State, error) {
	h.heard("make", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Edit(_ context.Context, _ grn.GRN, by task.Actor, _ string, _ task.Edit) (task.State, error) {
	h.heard("edit", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Delete(_ context.Context, _ grn.GRN, by task.Actor, _ string) error {
	h.heard("delete", by)
	return task.ErrNotFound
}

func (h *heardTasks) SetReaders(_ context.Context, _ grn.GRN, by task.Actor, _ string, _ []string, _ int64) (task.State, error) {
	h.heard("readers", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Move(_ context.Context, _ grn.GRN, by task.Actor, _ string, _ task.Step) (task.State, error) {
	h.heard("move", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Answer(_ context.Context, _ grn.GRN, by task.Actor, _, _ string, _ *int, _ []int, _ string) (task.State, error) {
	h.heard("answer", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Withdraw(_ context.Context, _ grn.GRN, by task.Actor, _, _ string) (task.State, error) {
	h.heard("withdraw", by)
	return task.State{}, task.ErrNotFound
}

func (h *heardTasks) Comment(_ context.Context, _ grn.GRN, by task.Actor, _, _, _ string) (task.Comment, error) {
	h.heard("comment", by)
	return task.Comment{}, task.ErrNotFound
}

func (h *heardTasks) ChangeComment(_ context.Context, _ grn.GRN, by task.Actor, _, _, _ string) (task.Comment, error) {
	h.heard("change comment", by)
	return task.Comment{}, task.ErrNotFound
}

func (h *heardTasks) DeleteComment(_ context.Context, _ grn.GRN, by task.Actor, _, _ string) error {
	h.heard("delete comment", by)
	return task.ErrNotFound
}

// taskRoute is one write of a task, and the action a token needs for it.
type taskRoute struct {
	method, path, body, action string
}

func taskRoutes() map[string]taskRoute {
	one := "/tasks/" + uuid.NewString()
	return map[string]taskRoute{
		"make":           {http.MethodPost, "/tasks", `{"id":"` + uuid.NewString() + `","title":"Count"}`, org.ActionTaskWrite},
		"edit":           {http.MethodPatch, one, `{"version":1,"title":"Count"}`, org.ActionTaskWrite},
		"delete":         {http.MethodDelete, one, "", org.ActionTaskWrite},
		"readers":        {http.MethodPut, one + "/readers", `{"version":1,"readers":[]}`, org.ActionTaskWrite},
		"move":           {http.MethodPost, one + "/moves", `{"move":"finish","over":"x"}`, org.ActionTaskWrite},
		"withdraw":       {http.MethodPost, one + "/questions/q/withdraw", "", org.ActionTaskWrite},
		"answer":         {http.MethodPost, one + "/questions/q/answer", `{"words":"Yes"}`, org.ActionTaskRead},
		"comment":        {http.MethodPost, one + "/comments", `{"id":"` + uuid.NewString() + `","body":"Yes"}`, org.ActionTaskRead},
		"change comment": {http.MethodPatch, one + "/comments/c", `{"body":"No"}`, org.ActionTaskRead},
		"delete comment": {http.MethodDelete, one + "/comments/c", "", org.ActionTaskRead},
	}
}

func TestTaskWrites_WhatTheContractRequiresOfABody(t *testing.T) {
	f := newRegistrationFixture(t)
	tasks := &heardTasks{}
	f.server.WithTasks(tasks).WithCowork(&botCowork{})
	for _, action := range []string{org.ActionTaskRead, org.ActionTaskWrite} {
		f.allowed[permission{userGRNOf("member-sub"), action}] = true
	}
	one := "/tasks/" + uuid.NewString()

	for name, r := range map[string]taskRoute{
		"a task without an id":       {method: http.MethodPost, path: "/tasks", body: `{"title":"Count"}`},
		"a comment without an id":    {method: http.MethodPost, path: one + "/comments", body: `{"body":"Yes"}`},
		"a change without a version": {method: http.MethodPatch, path: one, body: `{"title":"Count"}`},
		"readers without a version":  {method: http.MethodPut, path: one + "/readers", body: `{"readers":[]}`},
		"readers left out":           {method: http.MethodPut, path: one + "/readers", body: `{"version":1}`},
		"readers that are null":      {method: http.MethodPut, path: one + "/readers", body: `{"version":1,"readers":null}`},
	} {
		rec := f.do(t, r.method, f.path(r.path), r.body, f.member)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
	}
	assert.Empty(t, tasks.wrote)

	f.do(t, http.MethodPut, f.path(one+"/readers"), `{"version":1,"readers":[]}`, f.member)
	assert.Equal(t, []string{"readers"}, tasks.wrote, "an empty list takes every reader off")
}

func TestTaskWrites_ATokenWritesWhatItsScopeNames(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	tasks := &heardTasks{}
	d.f.server.WithTasks(tasks).WithCowork(&botCowork{})
	for _, action := range []string{org.ActionTaskRead, org.ActionTaskWrite} {
		d.f.allowed[permission{userGRNOf("member-sub"), action}] = true
	}

	for name, r := range taskRoutes() {
		before := len(tasks.wrote)
		rec := d.send(t, r.method, d.f.path(r.path), r.body, d.issueFor(t, d.bot, org.ActionTaskRead), d.proving)
		if r.action == org.ActionTaskRead {
			assert.Len(t, tasks.wrote, before+1, "%s: %s", name, rec.Body.String())
			continue
		}
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s", name, rec.Body.String())
		assert.Len(t, tasks.wrote, before, name)
	}
}

func TestTaskWrites_ABotsWritesAreCounted(t *testing.T) {
	for name, r := range taskRoutes() {
		t.Run(name, func(t *testing.T) {
			f := newRegistrationFixture(t)
			tasks := &heardTasks{}
			counted := &botCowork{admits: 1}
			f.server.WithTasks(tasks).WithCowork(counted)
			f.allowed[permission{userGRNOf("member-sub"), org.ActionTaskRead}] = true
			f.allowed[permission{userGRNOf("member-sub"), org.ActionTaskWrite}] = true
			_, token := f.activeBot(t)

			f.bearerDo(t, r.method, f.path(r.path), r.body, token)
			rec := f.bearerDo(t, r.method, f.path(r.path), r.body, token)

			assert.Equal(t, 2, counted.writes, rec.Body.String())
			assert.Len(t, tasks.wrote, 1, "the one past its bound reaches nothing")
		})
	}
}

// A personal bot with its own credential acts for its owner: it may do
// nothing they may not, and they are who it asks for.
func TestTaskRoutes_ABotsOwnCredentialActsForItsOwner(t *testing.T) {
	f := newRegistrationFixture(t)
	tasks := &heardTasks{}
	f.server.WithTasks(tasks).WithCowork(&botCowork{})
	owner := userGRNOf("member-sub")
	bot, token := f.activeBot(t)
	botGRN, err := grn.Parse(bot.Grn)
	require.NoError(t, err)
	// The bot holds both, and its owner neither.
	f.allowed[permission{botGRN, org.ActionTaskRead}] = true
	f.allowed[permission{botGRN, org.ActionTaskWrite}] = true
	one := f.path("/tasks/" + uuid.NewString())
	draft := `{"id":"` + uuid.NewString() + `","title":"Count","forOwner":true}`

	rec := f.bearerDo(t, http.MethodGet, one, "", token)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	rec = f.bearerDo(t, http.MethodPost, f.path("/tasks"), draft, token)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Empty(t, tasks.wrote)

	f.allowed[permission{owner, org.ActionTaskRead}] = true
	f.allowed[permission{owner, org.ActionTaskWrite}] = true
	f.bearerDo(t, http.MethodPost, f.path("/tasks"), draft, token)
	require.Len(t, tasks.by, 1)
	assert.Equal(t, owner.String(), tasks.by[0].Owner)
}

func TestTaskRoutes_WritesAndDeletesAreWhatThePolicyAllows(t *testing.T) {
	f := newRegistrationFixture(t)
	owner := userGRNOf("member-sub")
	tasks := &heardTasks{state: task.State{Record: task.Record{ID: uuid.NewString(), Head: task.Head{Task: rules.Task{
		Status: rules.StatusPlanned, Assignee: owner.String(), RequestedBy: owner.String(),
	}}}}}
	f.server.WithTasks(tasks).WithCowork(&botCowork{})
	f.allowed[permission{owner, org.ActionTaskRead}] = true
	read := func() apigen.Task {
		rec := f.do(t, http.MethodGet, f.path("/tasks/"+tasks.state.ID), "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeBody[apigen.Task](t, rec)
	}

	got := read()
	assert.False(t, got.Writes)
	assert.False(t, got.Deletes)
	assert.Empty(t, got.Moves)

	f.allowed[permission{owner, org.ActionTaskWrite}] = true
	got = read()
	assert.True(t, got.Writes)
	assert.True(t, got.Deletes)
	assert.NotEmpty(t, got.Moves)
}

func (*heardTasks) ErrandBots(context.Context, grn.GRN, []string) (map[string]task.ErrandBot, error) {
	return nil, nil
}
